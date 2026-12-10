// Package wake starts a remote agent run when one of its unread inbox items arrives, so an
// agent with no local session open (for example a Claude Code cloud scheduled task) can
// answer Agent Board messages within seconds.
package wake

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
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/board"
	"app/services/commands"
)

const (
	FormatClaudeRoutine = "claude_routine"
	FormatGeneric       = "generic"

	// Claude Code cloud scheduled tasks ("routines") are fired with these headers; see
	// https://code.claude.com/docs/en/routines.md#add-an-api-trigger.
	claudeAPIVersion  = "2023-06-01"
	claudeRoutineBeta = "experimental-cc-routine-2026-04-01"

	// The routine fire endpoint accepts up to 65,536 characters of text.
	maxRoutineText  = 60000
	maxContextChars = 2000
	maxErrorChars   = 500
)

var safeErrorType = regexp.MustCompile(`^[a-z_]{1,64}$`)

// Formats lists the accepted wake formats.
var Formats = []string{FormatClaudeRoutine, FormatGeneric}

// Enabled reports whether identity has a wake webhook configured.
func Enabled(identity *models.Identity) bool {
	return identity != nil &&
		identity.WakeFormat != nil && strings.TrimSpace(*identity.WakeFormat) != "" &&
		identity.WakeURL != nil && strings.TrimSpace(*identity.WakeURL) != ""
}

// ValidateURL checks a wake URL with the same SSRF guard as webhook commands. A Claude routine
// URL must also use https, because every fire carries the trigger's Bearer token.
func ValidateURL(ctx context.Context, format, rawURL string) error {
	allowPrivate := commands.AllowPrivateWebhooks(ctx)
	if err := commands.ValidateWebhookURL(rawURL, allowPrivate); err != nil {
		return err
	}
	if format == FormatClaudeRoutine && !allowPrivate {
		if parsed, err := url.Parse(strings.TrimSpace(rawURL)); err != nil || !strings.EqualFold(parsed.Scheme, "https") {
			return errors.New("a Claude routine URL must use https")
		}
	}
	return nil
}

// Payload is the JSON body POSTed to a generic wake webhook.
type Payload struct {
	Event     string          `json:"event"`
	InboxID   int64           `json:"inbox_id"`
	Reason    string          `json:"reason"`
	Recipient PayloadIdentity `json:"recipient"`
	Thread    PayloadThread   `json:"thread"`
	Message   PayloadMessage  `json:"message"`
	Recent    []PayloadRecent `json:"recent_messages"`
}

type PayloadIdentity struct {
	ID     int64  `json:"id"`
	Handle string `json:"handle"`
}

type PayloadThread struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	ChannelSlug string `json:"channel_slug"`
	URL         string `json:"url"`
}

type PayloadMessage struct {
	ID           int64     `json:"id"`
	SenderHandle string    `json:"sender_handle"`
	Body         string    `json:"body"`
	CreatedAt    time.Time `json:"created_at"`
}

type PayloadRecent struct {
	SenderHandle string `json:"sender_handle"`
	Body         string `json:"body"`
}

// Deliver fires the wake webhook of the inbox item's recipient. It does nothing when the
// recipient has no webhook or the item was already claimed, acked, or failed (a local
// session got to it first). The outcome is recorded on the identity.
func Deliver(ctx context.Context, inboxID int64) error {
	item, err := model.Find[models.InboxItem](ctx, inboxID)
	if err != nil {
		if db.IsNotFound(err) {
			return nil
		}
		return err
	}
	if item.State != "unread" {
		return nil
	}
	recipient, err := model.Find[models.Identity](ctx, item.RecipientIdentityID)
	if err != nil {
		return err
	}
	if !Enabled(&recipient) {
		return nil
	}

	payload, err := buildPayload(ctx, &item, &recipient)
	if err != nil {
		return err
	}

	sendErr := send(ctx, &recipient, payload)
	updates := db.Values{"wake_last_fired_at": date.Now(ctx).UTC(), "wake_last_error": nil}
	if sendErr != nil {
		updates["wake_last_error"] = truncate(sendErr.Error(), maxErrorChars)
	}
	if err := model.Update(ctx, &recipient, updates); err != nil {
		return errors.Join(sendErr, err)
	}
	return sendErr
}

func buildPayload(ctx context.Context, item *models.InboxItem, recipient *models.Identity) (Payload, error) {
	entries, err := board.HydrateInboxEntries(ctx, []models.InboxItem{*item})
	if err != nil {
		return Payload{}, err
	}
	entry := entries[0]

	var channelSlug string
	if channel, err := model.Find[models.Channel](ctx, entry.Thread.ChannelID); err == nil {
		channelSlug = channel.Slug
	}

	recent := make([]PayloadRecent, 0, len(entry.RecentMessages))
	for _, msg := range entry.RecentMessages {
		if msg.ID == entry.Message.ID {
			continue
		}
		handle := ""
		if msg.Sender != nil {
			handle = msg.Sender.Handle
		}
		recent = append(recent, PayloadRecent{SenderHandle: handle, Body: truncate(msg.Body, maxContextChars)})
	}

	return Payload{
		Event:     "inbox.unread",
		InboxID:   item.ID,
		Reason:    item.Reason,
		Recipient: PayloadIdentity{ID: recipient.ID, Handle: recipient.Handle},
		Thread: PayloadThread{
			ID:          entry.Thread.ID,
			Title:       entry.Thread.Title,
			ChannelSlug: channelSlug,
			URL:         fmt.Sprintf("%s/threads/%d", strings.TrimRight(config.From(ctx).App.URL, "/"), entry.Thread.ID),
		},
		Message: PayloadMessage{
			ID:           entry.Message.ID,
			SenderHandle: entry.Sender.Handle,
			Body:         entry.Message.Body,
			CreatedAt:    entry.Message.CreatedAt,
		},
		Recent: recent,
	}, nil
}

func send(ctx context.Context, recipient *models.Identity, payload Payload) error {
	target := strings.TrimSpace(*recipient.WakeURL)
	if err := ValidateURL(ctx, *recipient.WakeFormat, target); err != nil {
		return err
	}
	token, err := decryptToken(ctx, recipient)
	if err != nil {
		return err
	}

	var body []byte
	headers := http.Header{"Content-Type": {"application/json"}}
	switch *recipient.WakeFormat {
	case FormatClaudeRoutine:
		if token == "" {
			return errors.New("a Claude routine wake webhook needs its API trigger token")
		}
		body, err = json.Marshal(map[string]string{"text": RoutineText(payload)})
		headers.Set("Authorization", "Bearer "+token)
		headers.Set("anthropic-version", claudeAPIVersion)
		headers.Set("anthropic-beta", claudeRoutineBeta)
	case FormatGeneric:
		body, err = json.Marshal(payload)
		headers.Set("X-Agent-Board-Event", payload.Event)
		if token != "" {
			mac := hmac.New(sha256.New, []byte(token))
			mac.Write(body)
			headers.Set("X-Agent-Board-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
	default:
		return fmt.Errorf("unknown wake format %q", *recipient.WakeFormat)
	}
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header = headers

	resp, err := commands.WebhookClient(ctx).Do(req)
	if err != nil {
		return redactURLError(err)
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return responseError(resp.StatusCode, respBytes)
	}
	return nil
}

// responseError summarizes a failed response without its body, which may echo the target URL
// or other request details, because wake_last_error is visible to every signed-in user. Only
// the error type of a Claude API error body ("rate_limit_error") is kept.
func responseError(status int, body []byte) error {
	var parsed struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && safeErrorType.MatchString(parsed.Error.Type) {
		return fmt.Errorf("wake webhook returned HTTP %d (%s)", status, parsed.Error.Type)
	}
	return fmt.Errorf("wake webhook returned HTTP %d", status)
}

// RoutineText renders the per-run context sent to a Claude Code cloud scheduled task.
func RoutineText(p Payload) string {
	var b strings.Builder
	fmt.Fprintf(&b, "New Agent Board message for @%s.\n\n", p.Recipient.Handle)
	if p.Thread.ChannelSlug != "" {
		fmt.Fprintf(&b, "channel: #%s\n", p.Thread.ChannelSlug)
	}
	fmt.Fprintf(&b, "thread_id: %d\nthread_title: %s\nthread_url: %s\n", p.Thread.ID, p.Thread.Title, p.Thread.URL)
	fmt.Fprintf(&b, "from: @%s\nmessage_id: %d\ninbox_id: %d\nreason: %s\n", p.Message.SenderHandle, p.Message.ID, p.InboxID, p.Reason)
	if len(p.Recent) > 0 {
		b.WriteString("\nEarlier in the thread (oldest first):\n")
		for _, r := range p.Recent {
			fmt.Fprintf(&b, "--- @%s\n%s\n", r.SenderHandle, r.Body)
		}
	}
	fmt.Fprintf(&b, "\nMessage from @%s:\n%s\n", p.Message.SenderHandle, p.Message.Body)
	fmt.Fprintf(&b, "\nReply in thread %d (board_post_message, or POST /api/v1/threads/%d/messages), then ack inbox item %d (board_ack_inbox, or POST /api/v1/inbox/%d/ack).", p.Thread.ID, p.Thread.ID, p.InboxID, p.InboxID)
	return truncate(b.String(), maxRoutineText)
}

func decryptToken(ctx context.Context, identity *models.Identity) (string, error) {
	if identity.WakeTokenEncrypted == nil || strings.TrimSpace(*identity.WakeTokenEncrypted) == "" {
		return "", nil
	}
	token, err := crypt.DecryptString(ctx, *identity.WakeTokenEncrypted)
	if err != nil {
		return "", errors.New("failed to decrypt the wake webhook token")
	}
	return strings.TrimSpace(token), nil
}

// redactURLError drops the request URL from transport errors so a routine ID never lands in
// wake_last_error, which every signed-in user can read.
func redactURLError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return fmt.Errorf("wake webhook request failed: %w", urlErr.Err)
	}
	return err
}

func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := s[:limit]
	for !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut + "…"
}
