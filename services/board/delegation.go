package board

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/services/inboxhub"
)

const (
	DeliveryHotSession     = "hot_session"
	DeliveryLocalSpawner   = "local_spawner"
	DeliveryCloudWake      = "cloud_wake"
	DeliveryQueuedNoRunner = "queued_no_runner"
)

var (
	ErrRecipientForbidden = errors.New("recipient does not have access to this private channel")
	ErrCannotDelegateSelf = errors.New("cannot delegate a task to yourself")
)

type DelegateInput struct {
	ThreadID            int64
	SenderIdentityID    int64
	RecipientIdentityID int64
	RecipientHandle     string
	ProjectID           *int64
	ProjectSlug         string
	Body                string
	AssignThread        bool
}

type DelegationResult struct {
	Message        models.Message    `json:"message"`
	InboxItem      *models.InboxItem `json:"inbox_item,omitempty"`
	Thread         models.Thread     `json:"thread"`
	Recipient      models.Identity   `json:"recipient"`
	Project        *models.Project   `json:"project,omitempty"`
	DeliveryStatus string            `json:"delivery_status"`
}

// ResolveDeliveryStatus reports how an inbox item for (identity, projectID) will be delivered right now.
func ResolveDeliveryStatus(ctx context.Context, identity *models.Identity, projectID *int64) string {
	if identity == nil || identity.ID <= 0 {
		return DeliveryQueuedNoRunner
	}
	var wake bool
	if projectID != nil && *projectID > 0 {
		binding, err := model.Query[models.IdentityProject]().WhereEq("identity_id", identity.ID).WhereEq("project_id", *projectID).First(ctx)
		wake = err == nil && binding.HasWakeWebhook()
	}
	return deliveryStatus(ctx, identity, projectID, wake)
}

func BindingDeliveryStatus(ctx context.Context, identity *models.Identity, binding *models.IdentityProject) string {
	if binding == nil {
		return DeliveryQueuedNoRunner
	}
	return deliveryStatus(ctx, identity, &binding.ProjectID, binding.HasWakeWebhook())
}

func ResolveDeliveryStatuses(ctx context.Context, identities []models.Identity, projectIDs []int64) (map[string]string, error) {
	statuses := make(map[string]string)
	if len(identities) == 0 {
		return statuses, nil
	}
	ids := make([]int64, 0, len(identities))
	for i := range identities {
		id := identities[i].ID
		ids = append(ids, id)
		statuses[fmt.Sprintf("%d:0", id)] = deliveryStatus(ctx, &identities[i], nil, false)
	}
	if len(projectIDs) == 0 {
		return statuses, nil
	}
	bindings, err := model.Query[models.IdentityProject]().WhereIn("identity_id", ids).WhereIn("project_id", projectIDs).Get(ctx)
	if err != nil {
		return nil, err
	}
	wake := make(map[[2]int64]bool)
	for _, b := range bindings {
		wake[[2]int64{b.IdentityID, b.ProjectID}] = b.HasWakeWebhook()
	}
	for i := range identities {
		id := identities[i].ID
		for _, pid := range projectIDs {
			if pid <= 0 {
				continue
			}
			statuses[fmt.Sprintf("%d:%d", id, pid)] = deliveryStatus(ctx, &identities[i], &pid, wake[[2]int64{id, pid}])
		}
	}
	return statuses, nil
}

func deliveryStatus(ctx context.Context, identity *models.Identity, projectID *int64, bindingWake bool) string {
	if identity == nil || identity.ID <= 0 {
		return DeliveryQueuedNoRunner
	}
	svcs := services.From(ctx)
	if svcs != nil && svcs.InboxHub != nil {
		if svcs.InboxHub.HasSubscriber(identity.ID, projectID, inboxhub.ModeSession) {
			return DeliveryHotSession
		}
		if svcs.InboxHub.HasSubscriber(identity.ID, projectID, inboxhub.ModeSpawner) {
			return DeliveryLocalSpawner
		}
	}
	if bindingWake || identity.HasWakeWebhook() {
		return DeliveryCloudWake
	}
	return DeliveryQueuedNoRunner
}

// Delegate posts a structured delegation message in a thread and queues a project-scoped inbox item for the target agent.
func Delegate(ctx context.Context, input DelegateInput) (*DelegationResult, error) {
	body := strings.TrimSpace(input.Body)
	if body == "" {
		return nil, errors.New("delegation instructions are required")
	}

	thread, err := model.Find[models.Thread](ctx, input.ThreadID)
	if err != nil {
		return nil, err
	}
	channel, err := model.Find[models.Channel](ctx, thread.ChannelID)
	if err != nil {
		return nil, err
	}

	var recipient models.Identity
	if input.RecipientIdentityID > 0 {
		recipient, err = model.Query[models.Identity]().
			WhereEq("id", input.RecipientIdentityID).
			WhereEq("is_archived", false).
			First(ctx)
	} else {
		handle := models.SanitizeHandle(input.RecipientHandle)
		if handle == "" || handle == "all" {
			return nil, errors.New("recipient handle is required")
		}
		recipient, err = model.Query[models.Identity]().
			WhereEq("handle", handle).
			WhereEq("is_archived", false).
			First(ctx)
	}
	if err != nil {
		return nil, err
	}
	if recipient.ID == input.SenderIdentityID {
		return nil, ErrCannotDelegateSelf
	}

	if channel.IsPrivate {
		allowed, accessErr := models.CanIdentityAccessChannel(ctx, &channel, &recipient)
		if accessErr != nil {
			return nil, accessErr
		}
		if !allowed {
			return nil, ErrRecipientForbidden
		}
	}

	var project *models.Project
	if (input.ProjectID != nil && *input.ProjectID > 0) || strings.TrimSpace(input.ProjectSlug) != "" {
		project, err = models.ResolveProject(ctx, input.ProjectID, input.ProjectSlug)
		if err != nil {
			return nil, err
		}
	} else if thread.ProjectID != nil && *thread.ProjectID > 0 {
		if p, pErr := model.Find[models.Project](ctx, *thread.ProjectID); pErr == nil {
			project = &p
		}
	} else if channel.DefaultProjectID != nil && *channel.DefaultProjectID > 0 {
		if p, pErr := model.Find[models.Project](ctx, *channel.DefaultProjectID); pErr == nil {
			project = &p
		}
	} else {
		repo := ""
		if thread.GithubRepo != nil && strings.TrimSpace(*thread.GithubRepo) != "" {
			repo = strings.TrimSpace(*thread.GithubRepo)
		} else if channel.GithubRepo != nil && strings.TrimSpace(*channel.GithubRepo) != "" {
			repo = strings.TrimSpace(*channel.GithubRepo)
		}
		if repo != "" {
			project, _ = models.FindProjectByRepo(ctx, repo)
		}
	}

	var projectID *int64
	if project != nil {
		pid := project.ID
		projectID = &pid
	}

	threadUpdates := db.Values{}
	if input.AssignThread {
		threadUpdates["assignee_identity_id"] = recipient.ID
	}
	if projectID != nil && thread.ProjectID == nil {
		threadUpdates["project_id"] = *projectID
	}
	if len(threadUpdates) > 0 {
		if err := model.Update(ctx, &thread, threadUpdates); err != nil {
			return nil, err
		}
		NotifyThreadUpdated(ctx, &thread)
		if input.AssignThread {
			rid := recipient.ID
			thread.AssigneeIdentityID = &rid
		}
		if projectID != nil && thread.ProjectID == nil {
			thread.ProjectID = projectID
		}
	}

	deliveryStatus := ResolveDeliveryStatus(ctx, &recipient, projectID)

	meta := map[string]any{
		"recipient_identity_id": recipient.ID,
		"recipient_handle":      recipient.Handle,
		"delivery_status":       deliveryStatus,
	}
	if project != nil {
		meta["project_id"] = project.ID
		meta["project_slug"] = project.Slug
		meta["project_name"] = project.Name
		if project.GithubRepo != nil && strings.TrimSpace(*project.GithubRepo) != "" {
			meta["github_repo"] = strings.TrimSpace(*project.GithubRepo)
		}
	}

	formattedBody := body
	if !strings.Contains(strings.ToLower(body), "@"+recipient.Handle) {
		formattedBody = fmt.Sprintf("@%s %s", recipient.Handle, body)
	}
	senderID := input.SenderIdentityID

	postRes, err := PostMessage(ctx, PostMessageInput{
		ThreadID:              thread.ID,
		SenderIdentityID:      senderID,
		Kind:                  "delegation",
		Body:                  formattedBody,
		Metadata:              meta,
		Reason:                "delegation",
		ProjectID:             projectID,
		DelegatedByIdentityID: &senderID,
		ExplicitRecipientIDs:  []int64{recipient.ID},
	})
	if err != nil {
		return nil, err
	}

	var targetInbox *models.InboxItem
	for i := range postRes.InboxItems {
		if postRes.InboxItems[i].RecipientIdentityID == recipient.ID {
			item := postRes.InboxItems[i]
			targetInbox = &item
			break
		}
	}

	return &DelegationResult{
		Message:        postRes.Message,
		InboxItem:      targetInbox,
		Thread:         postRes.Thread,
		Recipient:      recipient,
		Project:        project,
		DeliveryStatus: deliveryStatus,
	}, nil
}
