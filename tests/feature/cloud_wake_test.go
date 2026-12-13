package feature_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/seeders"
	"app/events"
	"app/models"
	"app/services"
	"app/services/board"
	"app/services/wake"
	"app/tests"
)

func pendingWake(t *testing.T, status int) (*laraveltest.Client, *wakeRecorder, models.InboxItem) {
	t.Helper()
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	// Simulate the application stopping after commit, before its listener runs.
	eventtest.New(client, eventtest.Only(events.InboxUpdated{}))
	srv, rec := newWakeServer(t, status)
	sender, _ := createAgentWithToken(t, client, "wake-author", "codex")
	agent, _ := createAgentWithToken(t, client, "wake-runner", "custom")
	configureWake(t, client, &agent, wake.FormatGeneric, srv.URL+"/sensitive-path", "test-secret")
	thread := engineeringThread(t, client, sender.ID)
	post, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID: thread.ID, SenderIdentityID: sender.ID, Body: "@wake-runner check delivery",
	})
	if err != nil {
		t.Fatal(err)
	}
	item := post.InboxItems[0]
	client.AssertDatabaseHas("cloud_wakes", db.Values{"inbox_id": item.ID, "state": "pending", "attempts": 0})
	return client, rec, item
}

func TestCloudWakeRecoveryAndRollback(t *testing.T) {
	client, rec, item := pendingWake(t, http.StatusAccepted)
	ctx := client.Context()
	msg, err := model.Find[models.Message](ctx, item.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	pushes, unsubscribe := services.From(ctx).InboxHub.Subscribe(item.RecipientIdentityID)
	defer unsubscribe()
	cancel := errors.New("rollback")
	var rolledBack int64
	err = db.Transaction(ctx, func(tx context.Context) error {
		post, err := board.PostMessage(tx, board.PostMessageInput{
			ThreadID: item.ThreadID, SenderIdentityID: msg.SenderIdentityID, Body: "@wake-runner rollback",
		})
		if err != nil {
			return err
		}
		rolledBack = post.InboxItems[0].ID
		if _, err := db.Table("inbox_items").WhereEq("id", item.ID).Update(tx, db.Values{"state": "failed", "delivery_stage": "failed"}); err != nil {
			return err
		}
		if _, err := board.RetryInbox(tx, item.RecipientIdentityID, item.ID); err != nil {
			return err
		}
		return cancel
	})
	if !errors.Is(err, cancel) {
		t.Fatal(err)
	}
	client.AssertDatabaseMissing("cloud_wakes", db.Values{"inbox_id": rolledBack})
	client.AssertDatabaseMissing("cloud_wakes", db.Values{"inbox_id": item.ID, "retry_count": 1})
	if len(pushes) != 0 {
		t.Fatal("rolled-back inbox item reached the live runner")
	}
	if err := wake.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := wake.Deliver(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := wake.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if requests := rec.all(); len(requests) != 1 || requests[0].Header.Get("X-Agent-Board-Delivery") == "" {
		t.Fatalf("expected one identified delivery, got %d", len(requests))
	}
	client.AssertDatabaseHas("cloud_wakes", db.Values{"inbox_id": item.ID, "state": "sent", "attempts": 1})
}

func TestCloudWakeBackoffAndCap(t *testing.T) {
	client, rec, item := pendingWake(t, http.StatusTooManyRequests)
	ctx := client.Context()
	client.Freeze()
	for i, delay := range []time.Duration{0, time.Minute, 2 * time.Minute} {
		client.Travel(delay)
		if err := wake.Drain(ctx); err == nil {
			t.Fatal("expected rate limit")
		}
		if err := wake.Deliver(ctx, item.ID); err != nil {
			t.Fatal(err)
		}
		requests := rec.all()
		if len(requests) != i+1 || requests[i].Header.Get("X-Agent-Board-Delivery") != requests[0].Header.Get("X-Agent-Board-Delivery") {
			t.Fatalf("attempt %d produced %d calls or changed the delivery ID", i+1, len(requests))
		}
	}
	client.Travel(24 * time.Hour)
	if err := wake.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("cloud_wakes", db.Values{"inbox_id": item.ID, "state": "failed", "attempts": 3,
		"last_error": "wake webhook returned HTTP 429 (rate_limit_error)"})
	if len(rec.all()) != 3 {
		t.Fatal("exceeded retry cap")
	}
}

func TestCloudWakeRetrySucceedsOnce(t *testing.T) {
	client, rec, item := pendingWake(t, http.StatusTooManyRequests)
	ctx := client.Context()
	if err := wake.Drain(ctx); err == nil {
		t.Fatal("expected rate limit")
	}
	rec.mu.Lock()
	rec.status = http.StatusAccepted
	rec.mu.Unlock()
	client.Travel(time.Minute)
	if err := wake.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	client.Travel(time.Hour)
	if err := wake.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if len(rec.all()) != 2 {
		t.Fatal("expected one rejection followed by one successful delivery")
	}
	client.AssertDatabaseHas("cloud_wakes", db.Values{"inbox_id": item.ID, "state": "sent", "attempts": 2, "last_error": nil})
	client.AssertDatabaseHas("identities", db.Values{"id": item.RecipientIdentityID, "wake_last_error": nil})
}

type wakeTransport func(*http.Request) (*http.Response, error)

func (f wakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCloudWakeConnectionFailureAndLostResponse(t *testing.T) {
	client, rec, item := pendingWake(t, http.StatusOK)
	ctx := client.Context()
	calls := 0
	services.From(ctx).Webhook.Transport = wakeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return nil, &net.OpError{Op: "dial", Err: errors.New("unreachable")}
		}
		return nil, io.ErrUnexpectedEOF
	})
	if err := wake.Drain(ctx); err == nil {
		t.Fatal("expected a dial failure")
	}
	client.AssertDatabaseHas("cloud_wakes", db.Values{"inbox_id": item.ID, "state": "pending", "attempts": 1})
	client.Travel(time.Minute)
	if err := wake.Drain(ctx); err == nil {
		t.Fatal("expected an interrupted response")
	}
	client.Travel(time.Hour)
	if err := wake.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(rec.all()) != 0 {
		t.Fatal("only the pre-handoff failure should retry")
	}
	client.AssertDatabaseHas("cloud_wakes", db.Values{"inbox_id": item.ID, "state": "uncertain", "attempts": 2,
		"last_error": "Wake handoff unconfirmed, check runner status"})
}

func TestCloudWakeNeverReplaysAmbiguousDelivery(t *testing.T) {
	for _, crash := range []bool{false, true} {
		t.Run(map[bool]string{true: "interrupted", false: "gateway timeout"}[crash], func(t *testing.T) {
			client, rec, item := pendingWake(t, http.StatusGatewayTimeout)
			ctx := client.Context()
			want := 1
			if crash {
				want = 0
				if _, err := db.Table("cloud_wakes").WhereEq("inbox_id", item.ID).Update(ctx, db.Values{
					"state": "dispatching", "started_at": client.Now(), "attempts": 1,
				}); err != nil {
					t.Fatal(err)
				}
			} else if err := wake.Drain(ctx); err == nil {
				t.Fatal("expected gateway timeout")
			}
			client.Travel(time.Hour)
			if err := wake.Drain(ctx); err != nil {
				t.Fatal(err)
			}
			if len(rec.all()) != want {
				t.Fatal("ambiguous delivery was replayed")
			}
			client.AssertDatabaseHas("cloud_wakes", db.Values{"inbox_id": item.ID, "state": "uncertain", "attempts": 1})
		})
	}
}

func TestCloudWakeRechecksPendingWork(t *testing.T) {
	for _, change := range []string{"claimed", "acked", "archived", "revoked", "redirected", "retried"} {
		t.Run(change, func(t *testing.T) {
			client, rec, item := pendingWake(t, http.StatusOK)
			ctx := client.Context()
			var err error
			want := 0
			switch change {
			case "claimed":
				_, err = board.ClaimInboxItem(ctx, item.RecipientIdentityID, item.ID, 60, "local")
			case "acked":
				_, err = board.AckInbox(ctx, item.RecipientIdentityID, item.ID)
			case "archived":
				_, err = db.Table("identities").WhereEq("id", item.RecipientIdentityID).Update(ctx, db.Values{"is_archived": true})
			case "revoked":
				th, e := model.Find[models.Thread](ctx, item.ThreadID)
				if e != nil {
					t.Fatal(e)
				}
				_, err = db.Table("channels").WhereEq("id", th.ChannelID).Update(ctx, db.Values{"is_private": true})
			case "redirected":
				srv, other := newWakeServer(t, http.StatusOK)
				_, err = db.Table("identities").WhereEq("id", item.RecipientIdentityID).Update(ctx, db.Values{"wake_url": srv.URL})
				defer func() {
					if len(other.all()) != 0 {
						t.Error("pending wake redirected")
					}
				}()
			case "retried":
				want = 1
				if _, e := db.Table("inbox_items").WhereEq("id", item.ID).Update(ctx, db.Values{"state": "failed", "delivery_stage": "failed"}); e != nil {
					t.Fatal(e)
				}
				_, err = board.RetryInbox(ctx, item.RecipientIdentityID, item.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := wake.Drain(ctx); err != nil {
				t.Fatal(err)
			}
			if len(rec.all()) != want {
				t.Fatalf("got %d requests, want %d", len(rec.all()), want)
			}
			client.AssertDatabaseHas("cloud_wakes", db.Values{"inbox_id": item.ID, "retry_count": 0, "state": "skipped", "attempts": 0})
			if change == "retried" {
				client.AssertDatabaseHas("cloud_wakes", db.Values{"inbox_id": item.ID, "retry_count": 1, "state": "sent", "attempts": 1})
			}
		})
	}
}
