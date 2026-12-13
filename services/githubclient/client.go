package githubclient

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

const DefaultAPIBaseURL = "https://api.github.com"

var (
	safeGitHubSegment = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	ErrUnauthorized   = errors.New("githubclient: unauthorized or insufficient scope")
)

type Repository struct {
	FullName      string `json:"full_name"`
	Name          string `json:"name"`
	Owner         string `json:"owner"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"default_branch"`
	HTMLURL       string `json:"html_url"`
}

// ValidateRepo ensures repo is an owner/name pair with safe URL path segments.
func ValidateRepo(repo string) (string, string, error) {
	parts := strings.Split(strings.TrimSpace(repo), "/")
	if len(parts) != 2 || !isSafeGitHubSegment(parts[0]) || !isSafeGitHubSegment(parts[1]) {
		return "", "", fmt.Errorf("githubclient: invalid repo %q", repo)
	}
	return parts[0], parts[1], nil
}

// ValidateWorkflow ensures workflow is a safe single path segment (ID or filename).
func ValidateWorkflow(workflow string) (string, error) {
	clean := strings.TrimSpace(workflow)
	if !isSafeGitHubSegment(clean) {
		return "", fmt.Errorf("githubclient: invalid workflow %q", workflow)
	}
	return clean, nil
}

func isSafeGitHubSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." {
		return false
	}
	return safeGitHubSegment.MatchString(seg)
}

// ValidateHTTPURL ensures raw is an http or https URL with a non-empty host.
func ValidateHTTPURL(raw string) error {
	clean := strings.TrimSpace(raw)
	parsed, err := url.Parse(clean)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(parsed.Hostname()) == "" {
		return errors.New("URL must use http or https with a valid host")
	}
	return nil
}

type Client struct {
	BaseURL       string
	Token         string
	WebhookSecret string
	HTTP          *http.Client
}

func NewFromEnv() *Client {
	baseURL := strings.TrimRight(os.Getenv("GITHUB_API_URL"), "/")
	if baseURL == "" {
		baseURL = DefaultAPIBaseURL
	}
	return &Client{
		BaseURL:       baseURL,
		Token:         strings.TrimSpace(os.Getenv("GITHUB_TOKEN")),
		WebhookSecret: strings.TrimSpace(os.Getenv("GITHUB_WEBHOOK_SECRET")),
		HTTP:          &http.Client{Timeout: 15 * time.Second},
	}
}

// VerifyWebhookSignature validates X-Hub-Signature-256 against body using secret.
// Fails closed when secret is non-empty and signature is missing or mismatched.
func VerifyWebhookSignature(secret string, body []byte, sigHeader string) bool {
	if strings.TrimSpace(secret) == "" {
		return false
	}
	if !strings.HasPrefix(sigHeader, "sha256=") {
		return false
	}
	providedHex := strings.TrimPrefix(sigHeader, "sha256=")
	provided, err := hex.DecodeString(providedHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := mac.Sum(nil)
	return hmac.Equal(expected, provided)
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *Client) apiBase() string {
	if c != nil && strings.TrimSpace(c.BaseURL) != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return DefaultAPIBaseURL
}

// WithToken returns a shallow copy of Client configured with token when non-empty.
func (c *Client) WithToken(token string) *Client {
	clean := strings.TrimSpace(token)
	if c == nil || clean == "" {
		return c
	}
	clone := *c
	clone.Token = clean
	return &clone
}

func (c *Client) PostIssueComment(ctx context.Context, repo string, issueNumber int64, body string) (int64, error) {
	if c == nil || strings.TrimSpace(c.Token) == "" {
		return 0, errors.New("githubclient: GITHUB_TOKEN is not configured")
	}
	owner, name, err := ValidateRepo(repo)
	if err != nil {
		return 0, err
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]string{"body": body}); err != nil {
		return 0, err
	}

	endpoint := fmt.Sprintf("%s/repos/%s/%s/issues/%d/comments", c.apiBase(), url.PathEscape(owner), url.PathEscape(name), issueNumber)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "agent-board-go")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("githubclient: GitHub API %s returned %d: %s", endpoint, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	var parsed struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return 0, err
	}
	return parsed.ID, nil
}

func (c *Client) DispatchWorkflow(ctx context.Context, repo, workflow, ref string, inputs map[string]any) error {
	if c == nil || strings.TrimSpace(c.Token) == "" {
		return errors.New("githubclient: GITHUB_TOKEN is not configured")
	}
	owner, name, err := ValidateRepo(repo)
	if err != nil {
		return err
	}
	cleanWorkflow, err := ValidateWorkflow(workflow)
	if err != nil {
		return err
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = "main"
	}
	if inputs == nil {
		inputs = map[string]any{}
	}

	payload, err := json.Marshal(map[string]any{
		"ref":    ref,
		"inputs": inputs,
	})
	if err != nil {
		return err
	}

	endpoint := fmt.Sprintf("%s/repos/%s/%s/actions/workflows/%s/dispatches", c.apiBase(), url.PathEscape(owner), url.PathEscape(name), url.PathEscape(cleanWorkflow))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "agent-board-go")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("githubclient: workflow dispatch returned %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

// ListUserRepos fetches repositories accessible to Client.Token from GitHub
// (up to 200 most recently updated across owner, collaborator, and org memberships).
func (c *Client) ListUserRepos(ctx context.Context) ([]Repository, error) {
	if c == nil || strings.TrimSpace(c.Token) == "" {
		return nil, errors.New("githubclient: token is required to list repositories")
	}

	var repos []Repository
	seen := make(map[string]struct{})
	const perPage = 100

	for page := 1; page <= 2; page++ {
		endpoint := fmt.Sprintf(
			"%s/user/repos?sort=updated&per_page=%d&affiliation=owner,collaborator,organization_member&page=%d",
			c.apiBase(), perPage, page,
		)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.Token)
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "agent-board-go")

		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, err
		}

		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, fmt.Errorf("%w: HTTP %d", ErrUnauthorized, resp.StatusCode)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("githubclient: list user repos returned %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
		}

		var pageItems []struct {
			FullName      string `json:"full_name"`
			Name          string `json:"name"`
			Private       bool   `json:"private"`
			DefaultBranch string `json:"default_branch"`
			HTMLURL       string `json:"html_url"`
			Owner         struct {
				Login string `json:"login"`
			} `json:"owner"`
		}
		if err := json.Unmarshal(respBody, &pageItems); err != nil {
			return nil, err
		}

		for _, item := range pageItems {
			key := strings.ToLower(strings.TrimSpace(item.FullName))
			if key == "" {
				continue
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			repos = append(repos, Repository{
				FullName:      item.FullName,
				Name:          item.Name,
				Owner:         item.Owner.Login,
				Private:       item.Private,
				DefaultBranch: item.DefaultBranch,
				HTMLURL:       item.HTMLURL,
			})
		}

		if len(pageItems) < perPage {
			break
		}
	}

	return repos, nil
}
