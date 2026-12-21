package board

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"

	"app/events"
	"app/models"
	"app/services"
	"app/services/githubclient"
	"app/services/inboxhub"
)

var (
	mentionPattern        = regexp.MustCompile(`(?:^|[\s(\["'])@([a-z0-9][a-z0-9_-]{1,31})`)
	commandPattern        = regexp.MustCompile(`(?i)^/([a-z0-9][a-z0-9_-]{0,31})(?:\s+(.*))?$`)
	ErrInvalidReplyTarget = errors.New("reply_to_message_id must belong to this thread")
)

// ParseMentions extracts unique lowercase @handles from message text.
func ParseMentions(body string) []string {
	matches := mentionPattern.FindAllStringSubmatch(strings.ToLower(body), -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		handle := m[1]
		if _, ok := seen[handle]; ok {
			continue
		}
		seen[handle] = struct{}{}
		out = append(out, handle)
	}
	return out
}

// ParseLeadingCommand checks whether the first non-empty line begins with /command [args].
func ParseLeadingCommand(body string) (name string, args string, ok bool) {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") {
		return "", "", false
	}
	firstLine := trimmed
	if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
		firstLine = strings.TrimSpace(trimmed[:idx])
	}
	m := commandPattern.FindStringSubmatch(firstLine)
	if len(m) < 2 {
		return "", "", false
	}
	name = strings.ToLower(m[1])
	if len(m) >= 3 {
		args = strings.TrimSpace(m[2])
	}
	if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
		rest := strings.TrimSpace(trimmed[idx+1:])
		if rest != "" {
			if args != "" {
				args = args + "\n" + rest
			} else {
				args = rest
			}
		}
	}
	return name, args, true
}

type PostMessageInput struct {
	ThreadID              int64
	SenderIdentityID      int64
	ReplyToMessageID      *int64
	Kind                  string
	Body                  string
	Metadata              map[string]any
	Reason                string
	ProjectID             *int64
	DelegatedByIdentityID *int64
	ExplicitRecipientIDs  []int64
	GithubCommentID       *int64
	ForceGitHubSync       bool
	SkipGitHubSync        bool
	SuppressMentions      bool
	nudgeItemID           int64
}

type PostMessageResult struct {
	Message    models.Message     `json:"message"`
	InboxItems []models.InboxItem `json:"inbox_items"`
	Mentions   []string           `json:"mentions"`
	Thread     models.Thread      `json:"thread"`
}

// PostMessage persists a message, updates thread activity, and queues inbox items for @mentioned/targeted identities.
func PostMessage(ctx context.Context, input PostMessageInput) (*PostMessageResult, error) {
	body := strings.TrimSpace(input.Body)
	if body == "" {
		return nil, errors.New("message body is required")
	}

	kind := strings.TrimSpace(input.Kind)
	if kind == "" {
		kind = "message"
	}
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		reason = "mention"
	}

	mentions := ParseMentions(body)
	if input.nudgeItemID != 0 || input.SuppressMentions {
		mentions = nil
	}
	mentionsJSON, _ := json.Marshal(mentions)
	if mentions == nil {
		mentionsJSON = []byte("[]")
	}

	metaJSON := []byte("{}")
	if len(input.Metadata) > 0 {
		if encoded, err := json.Marshal(input.Metadata); err == nil {
			metaJSON = encoded
		}
	}

	var result PostMessageResult
	var channelSlug string
	var resolvedProject *models.Project
	var resolvedGithubRepo string

	err := db.Transaction(ctx, func(tx context.Context) error {
		if input.nudgeItemID != 0 {
			if err := checkNudge(tx, input.ExplicitRecipientIDs[0], input.nudgeItemID); err != nil {
				return err
			}
		}
		thread, err := model.Find[models.Thread](tx, input.ThreadID)
		if err != nil {
			return err
		}

		var (
			replyToID     *int64
			replyParent   *models.Message
			replySenderID int64
		)
		if input.ReplyToMessageID != nil {
			if *input.ReplyToMessageID <= 0 {
				return ErrInvalidReplyTarget
			}
			parent, pErr := model.Find[models.Message](tx, *input.ReplyToMessageID)
			if pErr != nil {
				if db.IsNotFound(pErr) {
					return ErrInvalidReplyTarget
				}
				return pErr
			}
			if parent.ThreadID != thread.ID {
				return ErrInvalidReplyTarget
			}
			_ = model.Load(tx, &parent, "sender")
			pid := parent.ID
			replyToID = &pid
			replyParent = &parent
			replySenderID = parent.SenderIdentityID
		}

		msg := models.Message{
			ThreadID:         thread.ID,
			SenderIdentityID: input.SenderIdentityID,
			ReplyToMessageID: replyToID,
			Kind:             kind,
			Body:             body,
			MentionsJSON:     string(mentionsJSON),
			MetadataJSON:     string(metaJSON),
			GithubCommentID:  input.GithubCommentID,
		}
		if err := model.Create(tx, &msg); err != nil {
			return err
		}
		if replyParent != nil {
			msg.ReplyTo = models.BuildMessageReplyPreview(replyParent)
		}

		now := date.Now(tx).UTC()
		if err := model.Update(tx, &thread, db.Values{"last_activity_at": now}); err != nil {
			return err
		}

		channel, chErr := model.Find[models.Channel](tx, thread.ChannelID)
		if chErr != nil && !db.IsNotFound(chErr) {
			return chErr
		}
		if chErr == nil {
			channelSlug = channel.Slug
		}

		var projectID *int64
		if input.ProjectID != nil && *input.ProjectID > 0 {
			projectID = input.ProjectID
		} else if thread.ProjectID != nil && *thread.ProjectID > 0 {
			projectID = thread.ProjectID
		} else if chErr == nil && channel.DefaultProjectID != nil && *channel.DefaultProjectID > 0 {
			projectID = channel.DefaultProjectID
		}
		if projectID != nil {
			if proj, pErr := model.Find[models.Project](tx, *projectID); pErr == nil {
				resolvedProject = &proj
			}
		} else {
			repoCandidate := ""
			if thread.GithubRepo != nil && strings.TrimSpace(*thread.GithubRepo) != "" {
				repoCandidate = strings.TrimSpace(*thread.GithubRepo)
			} else if chErr == nil && channel.GithubRepo != nil && strings.TrimSpace(*channel.GithubRepo) != "" {
				repoCandidate = strings.TrimSpace(*channel.GithubRepo)
			}
			if repoCandidate != "" {
				if proj, pErr := models.FindProjectByRepo(tx, repoCandidate); pErr == nil && proj != nil {
					resolvedProject = proj
					projectID = &proj.ID
				}
			}
		}
		if thread.GithubRepo != nil && strings.TrimSpace(*thread.GithubRepo) != "" {
			resolvedGithubRepo = strings.TrimSpace(*thread.GithubRepo)
		} else if resolvedProject != nil && resolvedProject.GithubRepo != nil && strings.TrimSpace(*resolvedProject.GithubRepo) != "" {
			resolvedGithubRepo = strings.TrimSpace(*resolvedProject.GithubRepo)
		} else if chErr == nil && channel.GithubRepo != nil && strings.TrimSpace(*channel.GithubRepo) != "" {
			resolvedGithubRepo = strings.TrimSpace(*channel.GithubRepo)
		}

		canReceive := func(ident *models.Identity) bool {
			if chErr != nil || !channel.IsPrivate {
				return true
			}
			ok, accessErr := models.CanIdentityAccessChannel(tx, &channel, ident)
			return accessErr == nil && ok
		}

		type inboxRecipient struct {
			id     int64
			reason string
		}
		recipients := make([]inboxRecipient, 0, len(mentions)+len(input.ExplicitRecipientIDs)+1)
		seen := make(map[int64]bool)

		for _, id := range input.ExplicitRecipientIDs {
			if id > 0 && id != input.SenderIdentityID && !seen[id] {
				ident, findErr := model.Find[models.Identity](tx, id)
				if findErr != nil || ident.IsArchived || !canReceive(&ident) {
					continue
				}
				seen[id] = true
				recipients = append(recipients, inboxRecipient{id: id, reason: reason})
			}
		}

		if len(mentions) > 0 {
			hasAll := false
			specificHandles := make([]string, 0, len(mentions))
			for _, h := range mentions {
				if h == "all" {
					hasAll = true
					continue
				}
				specificHandles = append(specificHandles, h)
			}

			if hasAll {
				var allIdentities []models.Identity
				if err := db.Table("identities").WhereEq("is_archived", false).OrderBy("id").GetInto(tx, &allIdentities); err != nil {
					return err
				}
				for i := range allIdentities {
					id := allIdentities[i]
					if id.ID != input.SenderIdentityID && !seen[id.ID] && isBroadcastableIdentity(&id) && canReceive(&id) {
						seen[id.ID] = true
						recipients = append(recipients, inboxRecipient{id: id.ID, reason: reason})
					}
				}
			}

			if len(specificHandles) > 0 {
				var matched []models.Identity
				if err := db.Table("identities").WhereIn("handle", specificHandles).WhereEq("is_archived", false).GetInto(tx, &matched); err != nil {
					return err
				}
				for i := range matched {
					id := matched[i]
					if id.ID != input.SenderIdentityID && !seen[id.ID] && canReceive(&id) {
						seen[id.ID] = true
						recipients = append(recipients, inboxRecipient{id: id.ID, reason: reason})
					}
				}
			}
		}

		// Notify the parent message's sender on a direct reply when they aren't already notified.
		if input.nudgeItemID == 0 && replySenderID > 0 && replySenderID != input.SenderIdentityID && !seen[replySenderID] {
			if parentSender, findErr := model.Find[models.Identity](tx, replySenderID); findErr == nil &&
				!parentSender.IsArchived && isBroadcastableIdentity(&parentSender) && canReceive(&parentSender) {
				seen[replySenderID] = true
				replyReason := "reply"
				if input.Reason != "" {
					replyReason = reason
				}
				recipients = append(recipients, inboxRecipient{id: replySenderID, reason: replyReason})
			}
		}

		if input.nudgeItemID != 0 && len(recipients) != 1 {
			return ErrInboxNotNudgeable
		}
		createdInbox := make([]models.InboxItem, 0, len(recipients))
		for _, r := range recipients {
			item := models.InboxItem{
				RecipientIdentityID:   r.id,
				MessageID:             msg.ID,
				ThreadID:              thread.ID,
				ProjectID:             projectID,
				DelegatedByIdentityID: input.DelegatedByIdentityID,
				Reason:                r.reason,
				State:                 "unread",
			}
			if err := model.Create(tx, &item); err != nil {
				return err
			}
			createdInbox = append(createdInbox, item)
		}
		if err := enqueueCloudWakes(tx, createdInbox); err != nil {
			return err
		}

		result = PostMessageResult{
			Message:    msg,
			InboxItems: createdInbox,
			Mentions:   mentions,
			Thread:     thread,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	_ = event.Dispatch(ctx, events.MessagePosted{
		ThreadID:  result.Thread.ID,
		MessageID: result.Message.ID,
		ChannelID: result.Thread.ChannelID,
	})
	var senderHandle string
	if len(result.InboxItems) > 0 {
		if sender, sErr := model.Find[models.Identity](ctx, result.Message.SenderIdentityID); sErr == nil {
			senderHandle = sender.Handle
		}
	}
	projectSlug := ""
	if resolvedProject != nil {
		projectSlug = resolvedProject.Slug
	}
	svcs := services.From(ctx)
	for _, item := range result.InboxItems {
		if svcs != nil && svcs.InboxHub != nil {
			pushEv := inboxhub.InboxPushEvent{
				InboxID:      item.ID,
				IdentityID:   item.RecipientIdentityID,
				ThreadID:     result.Thread.ID,
				ChannelSlug:  channelSlug,
				ThreadTitle:  result.Thread.Title,
				MessageID:    result.Message.ID,
				SenderHandle: senderHandle,
				Body:         result.Message.Body,
				Reason:       item.Reason,
				ProjectID:    item.ProjectID,
				ProjectSlug:  projectSlug,
				GithubRepo:   resolvedGithubRepo,
				CreatedAt:    item.CreatedAt,
			}
			publishInboxAfterCommit(ctx, svcs.InboxHub, pushEv)
		}
		dispatchInboxUpdate(ctx, item, result.Thread.ChannelID)
	}

	if !input.SkipGitHubSync && result.Thread.GithubSyncEnabled && result.Thread.GithubRepo != nil && result.Thread.GithubIssueNumber != nil && kind != "github_sync" {
		shouldPush := input.ForceGitHubSync
		if !shouldPush {
			integration, err := model.Query[models.GithubIntegration]().WhereEq("repo", *result.Thread.GithubRepo).First(ctx)
			if err == nil {
				shouldPush = !integration.PushHandoffsOnly
			} else if db.IsNotFound(err) {
				shouldPush = false
			}
		}
		if shouldPush {
			if _, err := PushMessageToGitHub(ctx, &result.Thread, &result.Message); err == nil {
				// Reload message so caller sees github_comment_id while preserving non-DB ReplyTo preview.
				if refreshed, err := model.Find[models.Message](ctx, result.Message.ID); err == nil {
					refreshed.ReplyTo = result.Message.ReplyTo
					result.Message = refreshed
				}
			}
		}
	}

	return &result, nil
}

func isBroadcastableIdentity(id *models.Identity) bool {
	if id == nil || id.Handle == "board-bot" {
		return false
	}
	// Skip synthetic GitHub webhook sender shadow identities so @all only wakes real workspace humans and agents.
	if id.Kind == "human" && id.UserID == nil && (id.TokenHash == nil || strings.TrimSpace(*id.TokenHash) == "") {
		return false
	}
	return true
}

var inFlightGitHubSync sync.Map

// ResolveGitHubClient returns a repository-specific GitHub client if an encrypted override token
// is stored on its integration, otherwise falling back to the global GITHUB_TOKEN client.
func ResolveGitHubClient(ctx context.Context, repo string) (*githubclient.Client, error) {
	svcs := services.From(ctx)
	if svcs == nil || svcs.Github == nil {
		return nil, errors.New("github client is not available")
	}
	cleanRepo := strings.TrimSpace(repo)
	if cleanRepo != "" {
		integration, err := model.Query[models.GithubIntegration]().WhereEq("repo", cleanRepo).First(ctx)
		if err == nil && integration.AccessTokenEncrypted != nil && strings.TrimSpace(*integration.AccessTokenEncrypted) != "" {
			decrypted, err := crypt.DecryptString(ctx, *integration.AccessTokenEncrypted)
			if err != nil {
				return nil, fmt.Errorf("failed to decrypt custom GitHub token for %s: %w", cleanRepo, err)
			}
			if strings.TrimSpace(decrypted) != "" {
				return svcs.Github.WithToken(decrypted), nil
			}
		}
	}
	return svcs.Github, nil
}

// PushMessageToGitHub posts a board message as a GitHub Issue/PR comment with loop-prevention marker.
func PushMessageToGitHub(ctx context.Context, thread *models.Thread, msg *models.Message) (int64, error) {
	if thread.GithubRepo == nil || thread.GithubIssueNumber == nil {
		return 0, errors.New("thread is not linked to a GitHub issue or pull request")
	}
	if _, _, err := githubclient.ValidateRepo(*thread.GithubRepo); err != nil {
		return 0, err
	}
	if msg.GithubCommentID != nil {
		return *msg.GithubCommentID, nil
	}

	if _, loaded := inFlightGitHubSync.LoadOrStore(msg.ID, struct{}{}); loaded {
		return 0, errors.New("github sync already in flight for this message")
	}
	defer inFlightGitHubSync.Delete(msg.ID)

	if latest, err := model.Find[models.Message](ctx, msg.ID); err == nil && latest.GithubCommentID != nil {
		msg.GithubCommentID = latest.GithubCommentID
		return *latest.GithubCommentID, nil
	}

	ghClient, err := ResolveGitHubClient(ctx, *thread.GithubRepo)
	if err != nil {
		return 0, err
	}

	sender, err := model.Find[models.Identity](ctx, msg.SenderIdentityID)
	if err != nil {
		return 0, err
	}

	header := fmt.Sprintf("**@%s** (%s) via Agent Board", sender.Handle, sender.Vendor)
	marker := fmt.Sprintf("<!-- agent-board:msg:%d -->", msg.ID)
	payloadBody := fmt.Sprintf("%s\n\n%s\n\n%s", header, msg.Body, marker)

	commentID, err := ghClient.PostIssueComment(ctx, *thread.GithubRepo, *thread.GithubIssueNumber, payloadBody)
	if err != nil {
		return 0, err
	}

	if err := model.Update(ctx, msg, db.Values{"github_comment_id": commentID}); err != nil {
		return commentID, err
	}
	msg.GithubCommentID = &commentID
	return commentID, nil
}

var ErrInboxAlreadyClaimed = errors.New("inbox item is already claimed or handled")

type InboxEntry struct {
	InboxItem      models.InboxItem `json:"inbox_item"`
	Message        models.Message   `json:"message"`
	Sender         models.Identity  `json:"sender"`
	Thread         models.Thread    `json:"thread"`
	Project        *models.Project  `json:"project,omitempty"`
	RecentMessages []models.Message `json:"recent_messages"`
}

// ClaimInbox atomically claims up to limit unread (or expired-lease) inbox items for an identity.
func ClaimInbox(ctx context.Context, identityID int64, limit int, leaseSeconds int, claimedBy string) ([]InboxEntry, error) {
	return ClaimInboxForProjects(ctx, identityID, nil, limit, leaseSeconds, claimedBy)
}

// ClaimInboxForProjects atomically claims unread (or expired-lease) inbox items, optionally scoped to projectIDs.
func ClaimInboxForProjects(ctx context.Context, identityID int64, projectIDs []int64, limit int, leaseSeconds int, claimedBy string) ([]InboxEntry, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	if leaseSeconds <= 0 {
		leaseSeconds = 300
	}
	if leaseSeconds > 3600 {
		leaseSeconds = 3600
	}
	if strings.TrimSpace(claimedBy) == "" {
		claimedBy = fmt.Sprintf("identity-%d", identityID)
	}

	var claimed []models.InboxItem
	now := date.Now(ctx).UTC()
	expiresAt := now.Add(time.Duration(leaseSeconds) * time.Second)

	err := db.Transaction(ctx, func(tx context.Context) error {
		q := db.Table("inbox_items").
			WhereEq("recipient_identity_id", identityID).
			WhereGroup(func(q *db.Query) *db.Query {
				return q.WhereEq("state", "unread").
					OrWhereGroup(func(q2 *db.Query) *db.Query {
						return q2.WhereEq("state", "claimed").WhereIn("delivery_stage", []string{"pending", "claimed"}).Where("lease_expires_at", "<", now)
					})
			})
		if len(projectIDs) > 0 {
			q = q.WhereIn("project_id", projectIDs)
		}

		var rows []models.InboxItem
		err := q.OrderBy("id").
			Limit(limit).
			LockForUpdate().
			SkipLocked().
			GetInto(tx, &rows)
		if err != nil {
			return err
		}

		for i := range rows {
			item := rows[i]
			if err := model.Update(tx, &item, db.Values{
				"state":            "claimed",
				"delivery_stage":   "claimed",
				"claimed_by":       claimedBy,
				"claimed_at":       now,
				"lease_expires_at": expiresAt,
			}); err != nil {
				return err
			}
			item.State = "claimed"
			item.DeliveryStage = "claimed"
			item.ClaimedBy = &claimedBy
			item.ClaimedAt = &now
			item.LeaseExpiresAt = &expiresAt
			claimed = append(claimed, item)
		}

		_, err = db.Table("identities").WhereEq("id", identityID).Update(tx, db.Values{
			"status":       "online",
			"last_seen_at": now,
		})
		return err
	})
	if err != nil {
		return nil, err
	}

	entries, err := HydrateInboxEntries(ctx, claimed)
	if err == nil {
		for _, entry := range entries {
			dispatchInboxUpdate(ctx, entry.InboxItem, entry.Thread.ChannelID)
		}
	}
	return entries, err
}

// ClaimInboxItem atomically claims a single specific inbox item if unread or lease-expired.
func ClaimInboxItem(ctx context.Context, identityID, itemID int64, leaseSeconds int, claimedBy string) (*InboxEntry, error) {
	if leaseSeconds <= 0 {
		leaseSeconds = 300
	}
	if leaseSeconds > 3600 {
		leaseSeconds = 3600
	}
	if strings.TrimSpace(claimedBy) == "" {
		claimedBy = fmt.Sprintf("identity-%d", identityID)
	}

	now := date.Now(ctx).UTC()
	expiresAt := now.Add(time.Duration(leaseSeconds) * time.Second)

	var claimed models.InboxItem
	err := db.Transaction(ctx, func(tx context.Context) error {
		item, err := lockedInbox(tx, identityID, itemID)
		if err != nil {
			return err
		}
		if err := checkInboxAccess(tx, item); err != nil {
			return err
		}
		claimable := item.State == "unread" ||
			(item.State == "claimed" && item.BeforeDispatch() && item.LeaseExpiresAt != nil && !item.LeaseExpiresAt.After(now))
		if !claimable {
			return ErrInboxAlreadyClaimed
		}
		if err := model.Update(tx, &item, db.Values{
			"state":            "claimed",
			"delivery_stage":   "claimed",
			"claimed_by":       claimedBy,
			"claimed_at":       now,
			"lease_expires_at": expiresAt,
		}); err != nil {
			return err
		}
		item.State = "claimed"
		item.DeliveryStage = "claimed"
		item.ClaimedBy = &claimedBy
		item.ClaimedAt = &now
		item.LeaseExpiresAt = &expiresAt
		claimed = item

		_, err = db.Table("identities").WhereEq("id", identityID).Update(tx, db.Values{
			"status":       "online",
			"last_seen_at": now,
		})
		return err
	})
	if err != nil {
		return nil, err
	}

	entries, err := HydrateInboxEntries(ctx, []models.InboxItem{claimed})
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, &db.NotFoundError{Table: "inbox_items"}
	}
	dispatchInboxUpdate(ctx, entries[0].InboxItem, entries[0].Thread.ChannelID)
	return &entries[0], nil
}

func AckInbox(ctx context.Context, identityID, itemID int64) (models.InboxItem, error) {
	now := date.Now(ctx).UTC()
	var item models.InboxItem
	err := db.Transaction(ctx, func(tx context.Context) error {
		var err error
		item, err = lockedInbox(tx, identityID, itemID)
		if err != nil {
			return err
		}
		if item.State == "claimed" && item.BeforeDispatch() && item.LeaseExpiresAt != nil && !item.LeaseExpiresAt.After(now) {
			return errors.New("inbox lease has expired")
		}
		if err := model.Update(tx, &item, db.Values{
			"state":    "acked",
			"acked_at": now,
		}); err != nil {
			return err
		}
		item.State = "acked"
		item.AckedAt = &now
		return nil
	})
	if err != nil {
		return models.InboxItem{}, err
	}
	notifyInboxUpdated(ctx, item)
	return item, nil
}

// AckThreadInboxForIdentity marks unread inbox items for identityID in threadID as acked.
func AckThreadInboxForIdentity(ctx context.Context, identityID, threadID int64) (int64, error) {
	return ackUnread(ctx, identityID, "t.id = ?", threadID)
}

// ForceAckInbox marks any inbox item as acked regardless of expired lease state so humans can clear it from /inbox.
func ForceAckInbox(ctx context.Context, itemID int64) (models.InboxItem, error) {
	now := date.Now(ctx).UTC()
	var item models.InboxItem
	err := db.Transaction(ctx, func(tx context.Context) error {
		var rows []models.InboxItem
		if err := db.Table("inbox_items").
			WhereEq("id", itemID).
			LockForUpdate().
			GetInto(tx, &rows); err != nil {
			return err
		}
		if len(rows) == 0 {
			return &db.NotFoundError{Table: "inbox_items"}
		}
		item = rows[0]
		if err := model.Update(tx, &item, db.Values{
			"state":    "acked",
			"acked_at": now,
		}); err != nil {
			return err
		}
		item.State = "acked"
		item.AckedAt = &now
		return nil
	})
	if err != nil {
		return models.InboxItem{}, err
	}
	notifyInboxUpdated(ctx, item)
	return item, nil
}

// AckAllUnreadForIdentity marks all unread inbox items for identityID across visibleChannelIDs as acked.
func AckAllUnreadForIdentity(ctx context.Context, identityID int64, visibleChannelIDs []int64) (int64, error) {
	if len(visibleChannelIDs) == 0 {
		return 0, nil
	}
	return ackUnread(ctx, identityID, "t.channel_id in (?)", db.In(visibleChannelIDs))
}

func ackUnread(ctx context.Context, identityID int64, filter string, value any) (int64, error) {
	now := date.Now(ctx).UTC()
	rows, err := db.Select[struct{ ChannelID, Total int64 }](ctx, `
		with changed as (
			update inbox_items i set state = 'acked', acked_at = ?, updated_at = ?
			from threads t
			where i.thread_id = t.id and i.recipient_identity_id = ? and i.state = 'unread' and `+filter+`
			returning t.channel_id
		)
		select channel_id, count(*) as total from changed group by channel_id`, now, now, identityID, value)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, row := range rows {
		total += row.Total
		dispatchInboxUpdate(ctx, models.InboxItem{RecipientIdentityID: identityID, State: "acked"}, row.ChannelID)
	}
	return total, nil
}

func FailInbox(ctx context.Context, identityID, itemID int64, reason string) (models.InboxItem, error) {
	now := date.Now(ctx).UTC()
	errMsg := models.SafeInboxError(strings.TrimSpace(reason))
	var item models.InboxItem
	err := db.Transaction(ctx, func(tx context.Context) error {
		var err error
		item, err = lockedInbox(tx, identityID, itemID)
		if err != nil {
			return err
		}
		if item.State == "acked" || item.State == "failed" {
			return ErrDeliveryConflict
		}
		if item.State == "claimed" && item.BeforeDispatch() && item.LeaseExpiresAt != nil && !item.LeaseExpiresAt.After(now) {
			return errors.New("inbox lease has expired")
		}
		stage := item.DeliveryStage
		if item.BeforeDispatch() {
			stage = "uncertain"
		}
		if err := model.Update(tx, &item, db.Values{
			"state":          "failed",
			"delivery_stage": stage,
			"last_error":     errMsg,
		}); err != nil {
			return err
		}
		item.State = "failed"
		item.DeliveryStage = stage
		item.LastError = &errMsg
		return nil
	})
	if err != nil {
		return models.InboxItem{}, err
	}
	notifyInboxUpdated(ctx, item)
	return item, nil
}

func RenewInbox(ctx context.Context, identityID, itemID int64, leaseSeconds int) (models.InboxItem, error) {
	return RenewInboxAttempt(ctx, identityID, itemID, leaseSeconds, "")
}

func RenewInboxAttempt(ctx context.Context, identityID, itemID int64, leaseSeconds int, worker string) (models.InboxItem, error) {
	if leaseSeconds <= 0 {
		leaseSeconds = 300
	}
	if leaseSeconds > 3600 {
		leaseSeconds = 3600
	}
	now := date.Now(ctx).UTC()
	expiresAt := now.Add(time.Duration(leaseSeconds) * time.Second)

	var item models.InboxItem
	err := db.Transaction(ctx, func(tx context.Context) error {
		var err error
		item, err = lockedInbox(tx, identityID, itemID)
		if err != nil {
			return err
		}
		if worker != "" && (item.State != "claimed" || item.ClaimedBy == nil || *item.ClaimedBy != worker) {
			return ErrDeliveryConflict
		}
		if item.State != "claimed" {
			return fmt.Errorf("cannot renew inbox item in state %q", item.State)
		}
		if item.LeaseExpiresAt != nil && !item.LeaseExpiresAt.After(now) {
			return errors.New("inbox lease has expired")
		}
		if err := model.Update(tx, &item, db.Values{"lease_expires_at": expiresAt}); err != nil {
			return err
		}
		item.LeaseExpiresAt = &expiresAt
		return nil
	})
	if err != nil {
		return models.InboxItem{}, err
	}
	return item, nil
}

// HydrateInboxEntries enriches inbox items with their message, sender, thread, and recent thread context.
func HydrateInboxEntries(ctx context.Context, items []models.InboxItem) ([]InboxEntry, error) {
	entries := make([]InboxEntry, 0, len(items))
	if len(items) == 0 {
		return entries, nil
	}
	var anchors, threadIDs, projectIDs []int64
	for _, item := range items {
		anchors = append(anchors, item.MessageID)
		threadIDs = append(threadIDs, item.ThreadID)
		if item.ProjectID != nil {
			projectIDs = append(projectIDs, *item.ProjectID)
		}
	}

	pairs, err := db.Select[struct{ AnchorID, MessageID int64 }](ctx, `
		select a.id as anchor_id, recent.id as message_id
		from messages a cross join lateral (
			select id from messages where thread_id = a.thread_id and id <= a.id order by id desc limit 5
		) recent
		where a.id in (?) order by a.id, recent.id`, db.In(anchors))
	if err != nil {
		return nil, err
	}
	messageIDs := make([]int64, 0, len(pairs))
	for _, p := range pairs {
		messageIDs = append(messageIDs, p.MessageID)
	}
	if len(messageIDs) == 0 {
		return nil, &db.NotFoundError{Table: "messages"}
	}
	messages, err := model.Query[models.Message]().WhereIn("id", messageIDs).With("sender").Get(ctx)
	if err != nil {
		return nil, err
	}
	threads, err := model.Query[models.Thread]().WhereIn("id", threadIDs).Get(ctx)
	if err != nil {
		return nil, err
	}
	projects := map[int64]*models.Project{}
	if len(projectIDs) > 0 {
		rows, err := model.Query[models.Project]().WhereIn("id", projectIDs).Get(ctx)
		if err != nil {
			return nil, err
		}
		for i := range rows {
			projects[rows[i].ID] = &rows[i]
		}
	}
	byThread := make(map[int64]models.Thread, len(threads))
	for _, thread := range threads {
		byThread[thread.ID] = thread
	}
	byMessage := make(map[int64]models.Message, len(messages))
	for _, msg := range messages {
		byMessage[msg.ID] = msg
	}
	recent := make(map[int64][]models.Message, len(items))
	for _, p := range pairs {
		recent[p.AnchorID] = append(recent[p.AnchorID], byMessage[p.MessageID])
	}
	for _, item := range items {
		thread, ok := byThread[item.ThreadID]
		msg := byMessage[item.MessageID]
		if !ok || msg.Sender == nil || msg.ThreadID != thread.ID {
			return nil, &db.NotFoundError{Table: "messages"}
		}
		var project *models.Project
		if item.ProjectID != nil {
			project = projects[*item.ProjectID]
		}
		sender := *msg.Sender
		msg.Sender = nil
		entries = append(entries, InboxEntry{InboxItem: item, Message: msg, Sender: sender, Thread: thread, Project: project, RecentMessages: recent[item.MessageID]})
	}
	return entries, nil
}

// BuildPushEventForInboxItem builds an InboxPushEvent for an existing inbox item.
func BuildPushEventForInboxItem(ctx context.Context, item *models.InboxItem) (inboxhub.InboxPushEvent, error) {
	entries, err := HydrateInboxEntries(ctx, []models.InboxItem{*item})
	if err != nil {
		return inboxhub.InboxPushEvent{}, err
	}
	entry := entries[0]
	channelSlug := ""
	var channelRepo string
	if ch, err := model.Find[models.Channel](ctx, entry.Thread.ChannelID); err == nil {
		channelSlug = ch.Slug
		if ch.GithubRepo != nil {
			channelRepo = strings.TrimSpace(*ch.GithubRepo)
		}
	}
	projectSlug := ""
	githubRepo := ""
	if entry.Thread.GithubRepo != nil && strings.TrimSpace(*entry.Thread.GithubRepo) != "" {
		githubRepo = strings.TrimSpace(*entry.Thread.GithubRepo)
	}
	if entry.Project != nil {
		projectSlug = entry.Project.Slug
		if githubRepo == "" && entry.Project.GithubRepo != nil {
			githubRepo = strings.TrimSpace(*entry.Project.GithubRepo)
		}
	}
	if githubRepo == "" {
		githubRepo = channelRepo
	}
	return inboxhub.InboxPushEvent{
		InboxID:      entry.InboxItem.ID,
		RetryCount:   entry.InboxItem.RetryCount,
		IdentityID:   entry.InboxItem.RecipientIdentityID,
		ThreadID:     entry.Thread.ID,
		ChannelSlug:  channelSlug,
		ThreadTitle:  entry.Thread.Title,
		MessageID:    entry.Message.ID,
		SenderHandle: entry.Sender.Handle,
		Body:         entry.Message.Body,
		Reason:       entry.InboxItem.Reason,
		ProjectID:    entry.InboxItem.ProjectID,
		ProjectSlug:  projectSlug,
		GithubRepo:   githubRepo,
		CreatedAt:    entry.InboxItem.CreatedAt,
	}, nil
}

// ListUnreadPushEventsAfter includes unread retries at or below the resume cursor.
func ListUnreadPushEventsAfter(ctx context.Context, actor *models.Identity, afterID int64) ([]inboxhub.InboxPushEvent, error) {
	return ListUnreadPushEventsAfterForProjects(ctx, actor, afterID, nil)
}

// ListUnreadPushEventsAfterForProjects returns unread inbox push events optionally scoped to projectIDs.
func ListUnreadPushEventsAfterForProjects(ctx context.Context, actor *models.Identity, afterID int64, projectIDs []int64) ([]inboxhub.InboxPushEvent, error) {
	if actor == nil {
		return nil, nil
	}
	items, err := unreadInbox(actor.ID, projectIDs).Where("id", ">", afterID).Get(ctx)
	if err != nil {
		return nil, err
	}
	if afterID > 0 {
		retries, err := unreadInbox(actor.ID, projectIDs).Where("id", "<=", afterID).Where("retry_count", ">", 0).Get(ctx)
		if err != nil {
			return nil, err
		}
		items = append(retries, items...)
	}
	return inboxPushEvents(ctx, actor, items)
}

func unreadInbox(identityID int64, projectIDs []int64) *model.Builder[models.InboxItem] {
	query := model.Query[models.InboxItem]().WhereEq("recipient_identity_id", identityID).WhereEq("state", "unread")
	if len(projectIDs) > 0 {
		query = query.WhereIn("project_id", projectIDs)
	}
	return query.OrderBy("id").Limit(inboxPageSize)
}

func inboxPushEvents(ctx context.Context, actor *models.Identity, items []models.InboxItem) ([]inboxhub.InboxPushEvent, error) {
	if len(items) == 0 {
		return nil, nil
	}

	entries, err := HydrateInboxEntries(ctx, items)
	if err != nil {
		return nil, err
	}
	visibleChannels, err := models.VisibleChannelsForIdentity(ctx, actor)
	if err != nil {
		return nil, err
	}
	channelByID := make(map[int64]models.Channel, len(visibleChannels))
	for _, ch := range visibleChannels {
		channelByID[ch.ID] = ch
	}

	out := make([]inboxhub.InboxPushEvent, 0, len(entries))
	for _, entry := range entries {
		ch, visible := channelByID[entry.Thread.ChannelID]
		if !visible {
			continue
		}
		projectSlug := ""
		githubRepo := ""
		if entry.Thread.GithubRepo != nil && strings.TrimSpace(*entry.Thread.GithubRepo) != "" {
			githubRepo = strings.TrimSpace(*entry.Thread.GithubRepo)
		}
		if entry.Project != nil {
			projectSlug = entry.Project.Slug
			if githubRepo == "" && entry.Project.GithubRepo != nil {
				githubRepo = strings.TrimSpace(*entry.Project.GithubRepo)
			}
		}
		if githubRepo == "" && ch.GithubRepo != nil {
			githubRepo = strings.TrimSpace(*ch.GithubRepo)
		}
		out = append(out, inboxhub.InboxPushEvent{
			InboxID:      entry.InboxItem.ID,
			RetryCount:   entry.InboxItem.RetryCount,
			IdentityID:   entry.InboxItem.RecipientIdentityID,
			ThreadID:     entry.Thread.ID,
			ChannelSlug:  ch.Slug,
			ThreadTitle:  entry.Thread.Title,
			MessageID:    entry.Message.ID,
			SenderHandle: entry.Sender.Handle,
			Body:         entry.Message.Body,
			Reason:       entry.InboxItem.Reason,
			ProjectID:    entry.InboxItem.ProjectID,
			ProjectSlug:  projectSlug,
			GithubRepo:   githubRepo,
			CreatedAt:    entry.InboxItem.CreatedAt,
		})
	}
	return out, nil
}

// Helper for resolving githubclient.Client from services if needed elsewhere
var _ = (*githubclient.Client)(nil)
