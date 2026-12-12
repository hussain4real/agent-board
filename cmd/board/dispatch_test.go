package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBridgeKeepsThreadOrderWithoutBlockingOtherThreads(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	release := make(chan struct{})
	started := make(chan int64, 3)
	dispatcher := newThreadDispatcher(func(ctx context.Context, ev bridgePushEvent) error {
		started <- ev.InboxID
		if ev.InboxID == 1 {
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		return nil
	}, io.Discard)
	for _, ev := range []bridgePushEvent{{ThreadID: 1, InboxID: 1}, {ThreadID: 1, InboxID: 2}, {ThreadID: 2, InboxID: 3}} {
		if err := dispatcher.submit(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		select {
		case id := <-started:
			if id == 2 {
				t.Fatal("same-thread follow-up overtook the first turn")
			}
		case <-ctx.Done():
			t.Fatal("another thread was blocked")
		}
	}
	close(release)
	dispatcher.workers.Wait()
	select {
	case id := <-started:
		if id != 2 {
			t.Fatalf("unexpected final item %d", id)
		}
	default:
		t.Fatal("follow-up was lost")
	}
}

func TestBridgeRetriesOnlyBeforeHandoffAndRenewsLongTurn(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	renewed := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		var form struct {
			Stage     string `json:"stage"`
			ClaimedBy string `json:"claimed_by"`
		}
		if err := json.NewDecoder(req.Body).Decode(&form); err != nil || form.ClaimedBy == "" {
			t.Errorf("missing claim owner: %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		switch req.URL.Path {
		case "/api/v1/inbox/9/renew":
			select {
			case renewed <- struct{}{}:
			default:
			}
		case "/api/v1/inbox/9/delivery":
			calls = append(calls, form.Stage)
		case "/api/v1/inbox/9/retry":
			calls = append(calls, "retry")
		case "/api/v1/inbox/9/claim":
			calls = append(calls, "claim")
		default:
			t.Errorf("unexpected path %s", req.URL.Path)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	delivery := bridgeDelivery{cfg: Config{URL: server.URL}, client: server.Client(), inboxID: 9, worker: "test", lease: 1}
	for _, stage := range []string{"failed", "uncertain", "queued", "dispatched"} {
		err := delivery.dispatch(ctx, bridgePushEvent{InboxID: 9}, io.Discard, func() (string, error) {
			if stage == "dispatched" {
				select {
				case <-renewed:
				case <-ctx.Done():
					t.Fatal("no lease renewal")
				}
			}
			if stage == "failed" || stage == "uncertain" {
				return stage, errors.New("runner error")
			}
			return stage, nil
		})
		if (err != nil) != (stage == "failed" || stage == "uncertain") {
			t.Fatalf("stage %s: %v", stage, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"claim", "dispatching", "failed", "retry", "claim", "dispatching", "uncertain", "claim", "dispatching", "queued", "claim", "dispatching", "dispatched"}
	if !slices.Equal(calls, want) {
		t.Fatalf("unexpected delivery sequence %v", calls)
	}
}

func TestCodexExecFailureStage(t *testing.T) {
	original := codexBinary
	t.Cleanup(func() { codexBinary = original })
	dir := t.TempDir()
	for _, test := range []struct {
		name, binary, workdir, stage string
	}{
		{"missing executable", dir + "/missing", dir, "failed"},
		{"missing directory", "false", dir + "/missing", "failed"},
		{"nonzero exit", "false", dir, "uncertain"},
	} {
		t.Run(test.name, func(t *testing.T) {
			codexBinary = test.binary
			opts := bridgeOptions{Target: "codex-exec", Workdir: test.workdir}
			stage, err := runBridgeTarget(t.Context(), Config{}, opts, nil, bridgePushEvent{}, "", false, io.Discard, io.Discard)
			if err == nil || stage != test.stage {
				t.Fatalf("expected %s, got %s (%v)", test.stage, stage, err)
			}
		})
	}
}

func TestBridgeReservesLastRetryForManualRecovery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/v1/inbox/9/retry" {
			t.Error("bridge consumed the final manual retry")
		}
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	delivery := bridgeDelivery{cfg: Config{URL: server.URL}, client: server.Client(), inboxID: 9, worker: "test"}
	failure := errors.New("runner unavailable")
	err := delivery.dispatch(t.Context(), bridgePushEvent{InboxID: 9, RetryCount: 2}, io.Discard, func() (string, error) {
		return "failed", failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("expected original runner failure, got %v", err)
	}
}

func TestSpawnerReconnectRecoversMissedClaim(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var claims, runs atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/v1/inbox/stream":
			fmt.Fprint(writer, "retry: 500\n\nid: 8\nevent: inbox.item\ndata: {\"inbox_id\":8,\"thread_id\":1}\n\n")
		case "/api/v1/inbox/8/claim":
			if claims.Add(1) == 1 {
				writer.WriteHeader(http.StatusServiceUnavailable)
			}
		case "/api/v1/inbox/8/delivery":
			writer.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected path %s", req.URL.Path)
		}
	}))
	defer server.Close()
	cfg := Config{URL: server.URL}
	dispatcher := newThreadDispatcher(func(ctx context.Context, ev bridgePushEvent) error {
		delivery := bridgeDelivery{cfg: cfg, client: server.Client(), inboxID: ev.InboxID, worker: "test"}
		err := delivery.dispatch(ctx, ev, io.Discard, func() (string, error) {
			runs.Add(1)
			return "dispatched", nil
		})
		if err == nil {
			cancel()
		}
		return err
	}, io.Discard)
	err := runSSEBridgeWithQuery(ctx, cfg, 0, url.Values{"mode": {"spawner"}}, server.Client(), dispatcher.submit, io.Discard)
	dispatcher.workers.Wait()
	if err != nil || claims.Load() != 2 || runs.Load() != 1 {
		t.Fatalf("expected two claims and one run, got %d claims and %d runs (%v)", claims.Load(), runs.Load(), err)
	}
}

func TestBridgeReconnectAllowsOnlyNewRetryAttempt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		fmt.Fprint(writer, "retry: 500\n\nid: 8\nevent: inbox.item\ndata: {\"inbox_id\":8}\n\n")
		if req.Header.Get("Last-Event-ID") == "8" {
			fmt.Fprint(writer, "id: 8\nevent: inbox.item\ndata: {\"inbox_id\":8,\"retry_count\":1}\n\n")
			fmt.Fprint(writer, "id: 8\nevent: inbox.item\ndata: {\"inbox_id\":8,\"retry_count\":1}\n\n")
			fmt.Fprint(writer, "id: 9\nevent: inbox.item\ndata: {\"inbox_id\":9}\n\n")
		}
	}))
	defer server.Close()
	var attempts []int
	err := runSSEBridge(ctx, Config{URL: server.URL}, 0, server.Client(), func(_ context.Context, ev bridgePushEvent) error {
		if ev.InboxID == 9 {
			cancel()
		} else {
			attempts = append(attempts, ev.RetryCount)
		}
		return nil
	}, io.Discard)
	if err != nil || !slices.Equal(attempts, []int{0, 1}) {
		t.Fatalf("expected one initial and one retry delivery, got %v (%v)", attempts, err)
	}
}
