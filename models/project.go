package models

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

type Project struct {
	model.Model

	ID              int64     `json:"id"`
	Slug            string    `json:"slug"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	GithubRepo      *string   `json:"github_repo" db:"github_repo"`
	DefaultBranch   *string   `json:"default_branch" db:"default_branch"`
	CreatedByUserID *int64    `json:"created_by_user_id" db:"created_by_user_id"`
	IsArchived      bool      `json:"is_archived"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	Bindings []IdentityProject `json:"bindings,omitzero" model:"has_many"`
}

func (Project) TableName() string {
	return "projects"
}

type IdentityProject struct {
	model.Model

	ID                 int64      `json:"id"`
	IdentityID         int64      `json:"identity_id"`
	ProjectID          int64      `json:"project_id"`
	Status             string     `json:"status"` // online | idle | offline
	LastSeenAt         *time.Time `json:"last_seen_at"`
	Metadata           string     `json:"metadata"`
	WakeFormat         *string    `json:"wake_format"`
	WakeURL            *string    `json:"-"`
	WakeTokenEncrypted *string    `json:"-"`
	WakeLastFiredAt    *time.Time `json:"wake_last_fired_at"`
	WakeLastError      *string    `json:"wake_last_error"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`

	Identity *Identity `json:"identity,omitzero" model:"belongs_to"`
	Project  *Project  `json:"project,omitzero" model:"belongs_to"`
}

func (IdentityProject) TableName() string {
	return "identity_projects"
}

// HasWakeWebhook reports whether this project binding defines its own cloud wake webhook.
func (b *IdentityProject) HasWakeWebhook() bool {
	return b != nil &&
		b.WakeFormat != nil && strings.TrimSpace(*b.WakeFormat) != "" &&
		b.WakeURL != nil && strings.TrimSpace(*b.WakeURL) != ""
}

// ResolveProject looks up an active project by explicit ID or slug/repo string.
func ResolveProject(ctx context.Context, id *int64, slugOrRepo string) (*Project, error) {
	if id != nil && *id > 0 {
		p, err := model.Find[Project](ctx, *id)
		if err != nil {
			return nil, err
		}
		return &p, nil
	}
	clean := strings.TrimSpace(slugOrRepo)
	if clean == "" {
		return nil, nil
	}
	if strings.Contains(clean, "/") {
		p, err := model.Query[Project]().
			WhereEq("github_repo", clean).
			WhereEq("is_archived", false).
			First(ctx)
		if err == nil {
			return &p, nil
		}
		if !db.IsNotFound(err) {
			return nil, err
		}
	}
	p, err := model.Query[Project]().
		WhereEq("slug", SanitizeHandle(clean)).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// FindProjectByRepo returns the first non-archived project linked to github_repo, or nil if none.
func FindProjectByRepo(ctx context.Context, repo string) (*Project, error) {
	clean := strings.TrimSpace(repo)
	if clean == "" {
		return nil, nil
	}
	p, err := model.Query[Project]().
		WhereEq("github_repo", clean).
		WhereEq("is_archived", false).
		OrderBy("id").
		First(ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &p, nil
}

// ResolveProjectIDs resolves a list of project slugs or owner/repo names into unique project IDs.
func ResolveProjectIDs(ctx context.Context, refs []string) ([]int64, error) {
	seen := make(map[int64]bool, len(refs))
	ids := make([]int64, 0, len(refs))
	for _, ref := range refs {
		clean := strings.TrimSpace(ref)
		if clean == "" {
			continue
		}
		p, err := ResolveProject(ctx, nil, clean)
		if err != nil {
			return nil, err
		}
		if p != nil && !seen[p.ID] {
			seen[p.ID] = true
			ids = append(ids, p.ID)
		}
	}
	return ids, nil
}

// UpsertIdentityProjectBinding creates or updates an agent's presence binding for a project.
func UpsertIdentityProjectBinding(ctx context.Context, identityID, projectID int64, status string, metadata map[string]any) (IdentityProject, error) {
	st := strings.TrimSpace(status)
	if st == "" {
		st = "online"
	}
	now := date.Now(ctx).UTC()
	var metaStr *string
	if len(metadata) > 0 {
		if encoded, err := json.Marshal(metadata); err == nil {
			s := string(encoded)
			metaStr = &s
		}
	}

	existing, err := model.Query[IdentityProject]().
		WhereEq("identity_id", identityID).
		WhereEq("project_id", projectID).
		First(ctx)
	if err == nil {
		updates := db.Values{
			"status":       st,
			"last_seen_at": now,
		}
		if metaStr != nil {
			updates["metadata"] = *metaStr
		}
		if err := model.Update(ctx, &existing, updates); err != nil {
			return IdentityProject{}, err
		}
		existing.Status = st
		existing.LastSeenAt = &now
		if metaStr != nil {
			existing.Metadata = *metaStr
		}
		return existing, nil
	}
	if !db.IsNotFound(err) {
		return IdentityProject{}, err
	}

	meta := "{}"
	if metaStr != nil {
		meta = *metaStr
	}
	binding := IdentityProject{
		IdentityID: identityID,
		ProjectID:  projectID,
		Status:     st,
		LastSeenAt: &now,
		Metadata:   meta,
	}
	if err := model.Create(ctx, &binding); err != nil {
		return IdentityProject{}, err
	}
	return binding, nil
}
