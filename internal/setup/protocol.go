// Package setup contains the local-first Board helper and the relay protocol.
// Timestamps on the wire are UTC Unix milliseconds.
package setup

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

const Version = 1

var Vendors = []string{"claude-code", "codex", "antigravity"}

func Secret() string {
	var bytes [32]byte
	rand.Read(bytes[:])
	return base64.RawURLEncoding.EncodeToString(bytes[:])
}
func Challenge(value string) string {
	sum := sha256.Sum256([]byte(value))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type Start struct {
	Version   int      `json:"version"`
	Device    string   `json:"device"`
	Platform  string   `json:"platform"`
	Repo      string   `json:"repo"`
	Project   string   `json:"project"`
	Vendors   []string `json:"vendors"`
	Challenge string   `json:"challenge"`
	State     string   `json:"state"`
	Port      int      `json:"port"`
}
type Invitation struct {
	Ref       string `json:"ref"`
	Match     string `json:"match"`
	Version   int    `json:"version"`
	Workspace string `json:"workspace"`
}
type Exchange struct {
	Owner       int64             `json:"owner"`
	Proof       string            `json:"proof"`
	Ref         string            `json:"ref"`
	Code        string            `json:"code"`
	Verifier    string            `json:"verifier"`
	Credentials map[string]string `json:"credentials"`
}
type Installation struct {
	Ref       string  `json:"ref"`
	Workspace string  `json:"workspace"`
	Owner     int64   `json:"owner"`
	DeviceID  int64   `json:"device_id"`
	Startup   bool    `json:"startup"`
	Routes    []Route `json:"routes"`
}
type Route struct {
	Issue       string `json:"issue"`
	ResumeSeq   int64  `json:"resume_seq"`
	ID          int64  `json:"id"`
	Ref         string `json:"ref"`
	GrantID     int64  `json:"grant_id"`
	DeviceID    int64  `json:"device_id"`
	IdentityID  int64  `json:"identity_id"`
	Vendor      string `json:"vendor"`
	Handle      string `json:"handle"`
	ProjectID   int64  `json:"project_id"`
	Project     string `json:"project"`
	ThreadID    int64  `json:"thread_id"`
	Channels    string `json:"channels"`
	ApprovedAt  int64  `json:"approved_at"`
	ActivatedAt int64  `json:"activated_at"`
	ReportedAt  int64  `json:"reported_at"`
	RepliedAt   int64  `json:"replied_at"`
	ReplyID     int64  `json:"reply_id"`
	Worker      string `json:"worker"`
	Paused      int    `json:"paused"`
	Phase       string `json:"phase"`
	InFlight    int    `json:"in_flight"`
}
type Issue struct {
	ID     int64  `json:"route_id"`
	Seq    int64  `json:"resume_seq"`
	Reason string `json:"reason"`
}
type Report struct {
	Busy     bool    `json:"busy,omitempty"`
	Problems []Issue `json:"problems,omitempty"`
	GrantID  int64   `json:"grant_id"`
	Token    string  `json:"token"`
	State    string  `json:"state"`
}
type Job struct {
	ID           int64 `json:"job_id"`
	RouteID      int64 `json:"route_id"`
	ThreadID     int64 `json:"thread_id"`
	ParentID     int64 `json:"parent_id"`
	ProjectID    int64 `json:"project_id"`
	ChannelID    int64 `json:"channel_id"`
	IdentityID   int64 `json:"identity_id"`
	Verification int   `json:"verification"`
}
type Attempt struct {
	Job
	Key  string `json:"attempt"`
	Body string `json:"body,omitempty"`
}
type Message struct {
	ClientID   string `json:"client_id,omitempty"`
	ID         int64  `json:"id"`
	ThreadID   int64  `json:"thread_id"`
	ProjectID  int64  `json:"project_id"`
	ChannelID  int64  `json:"channel_id"`
	IdentityID int64  `json:"identity_id"`
	ParentID   int64  `json:"parent_id"`
	Title      string `json:"title"`
	Author     string `json:"author"`
	Body       string `json:"body"`
	Kind       string `json:"kind"`
	CreatedAt  int64  `json:"created_at"`
	Version    int64  `json:"version"`
	Deleted    int    `json:"deleted"`
	Target     int64  `json:"target"`
	Delivery   string `json:"delivery"`
}
type Result struct {
	State      string    `json:"state"`
	LeaseUntil int64     `json:"lease_until"`
	ReplyID    int64     `json:"reply_id"`
	Messages   []Message `json:"messages,omitempty"`
}
type Operation struct {
	RequireRoute bool   `json:"require_route,omitempty"`
	ID           string `json:"id"`
	Action       string `json:"action"`
	ProjectID    int64  `json:"project_id"`
	ChannelID    int64  `json:"channel_id"`
	ThreadID     int64  `json:"thread_id"`
	Title        string `json:"title"`
	Target       int64  `json:"target"`
	MessageID    int64  `json:"message_id"`
	Version      int64  `json:"version"`
	Body         string `json:"body"`
}
type Channel struct {
	Agents    []int64 `json:"agents"`
	ID        int64   `json:"channel_id"`
	ProjectID int64   `json:"project_id"`
	Name      string  `json:"name"`
	Slug      string  `json:"slug"`
	Project   string  `json:"project"`
	Private   int     `json:"private"`
	Personal  int     `json:"personal"`
}
type Identity struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Handle string `json:"handle"`
	Vendor string `json:"vendor"`
}
type Cursor struct {
	Directory     int64 `json:"directory,omitempty"`
	SnapshotFloor int64 `json:"snapshot_floor,omitempty"`
	Cursor        int64 `json:"cursor"`
	Revision      int64 `json:"revision"`
	AfterJob      int64 `json:"after_job"`
}
type Batch struct {
	Capacity int `json:"capacity,omitempty"`
	Cursor
	Compact    bool        `json:"compact,omitempty"`
	Operations []Operation `json:"operations,omitempty"`
	Reports    []Report    `json:"reports,omitempty"`
}
type Receipt struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}
type Delta struct {
	Cursor
	Compact    bool       `json:"compact"`
	Version    int        `json:"version"`
	Workspace  string     `json:"workspace"`
	Owner      int64      `json:"owner"`
	Actor      int64      `json:"actor"`
	ReceivedAt int64      `json:"received_at"`
	Accepted   []Receipt  `json:"accepted"`
	Reset      bool       `json:"reset"`
	More       bool       `json:"more"`
	Changes    []Message  `json:"changes"`
	Channels   []Channel  `json:"channels"`
	Identities []Identity `json:"identities"`
	Routes     []Route    `json:"routes"`
	Jobs       []Job      `json:"jobs"`
}
