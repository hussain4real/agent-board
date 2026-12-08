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
	"os"
	"strings"
	"time"
)

const DefaultAPIBaseURL = "https://api.github.com"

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

func (c *Client) PostIssueComment(ctx context.Context, repo string, issueNumber int64, body string) (int64, error) {
	if c == nil || strings.TrimSpace(c.Token) == "" {
		return 0, errors.New("githubclient: GITHUB_TOKEN is not configured")
	}
	parts := strings.Split(strings.TrimSpace(repo), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return 0, fmt.Errorf("githubclient: invalid repo %q", repo)
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]string{"body": body}); err != nil {
		return 0, err
	}

	endpoint := fmt.Sprintf("%s/repos/%s/%s/issues/%d/comments", c.apiBase(), parts[0], parts[1], issueNumber)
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
	parts := strings.Split(strings.TrimSpace(repo), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return fmt.Errorf("githubclient: invalid repo %q", repo)
	}
	if strings.TrimSpace(ref) == "" {
		ref = "dev"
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

	endpoint := fmt.Sprintf("%s/repos/%s/%s/actions/workflows/%s/dispatches", c.apiBase(), parts[0], parts[1], workflow)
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
