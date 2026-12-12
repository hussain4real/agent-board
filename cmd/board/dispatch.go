package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

type threadDispatcher struct {
	active  chan struct{}
	backlog chan struct{}
	mu      sync.Mutex
	tails   map[int64]chan struct{}
	workers sync.WaitGroup
	run     func(context.Context, bridgePushEvent) error
	errOut  io.Writer
}

func newThreadDispatcher(run func(context.Context, bridgePushEvent) error, errOut io.Writer) *threadDispatcher {
	return &threadDispatcher{
		active:  make(chan struct{}, 4),
		backlog: make(chan struct{}, 128),
		tails:   make(map[int64]chan struct{}),
		run:     run,
		errOut:  errOut,
	}
}

func (dispatcher *threadDispatcher) submit(ctx context.Context, ev bridgePushEvent) error {
	select {
	case dispatcher.backlog <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	done := make(chan struct{})
	dispatcher.mu.Lock()
	prior := dispatcher.tails[ev.ThreadID]
	dispatcher.tails[ev.ThreadID] = done
	dispatcher.mu.Unlock()

	dispatcher.workers.Go(func() {
		defer func() {
			dispatcher.mu.Lock()
			if dispatcher.tails[ev.ThreadID] == done {
				delete(dispatcher.tails, ev.ThreadID)
			}
			close(done)
			dispatcher.mu.Unlock()
			<-dispatcher.backlog
		}()
		if prior != nil {
			select {
			case <-prior:
			case <-ctx.Done():
				return
			}
		}
		select {
		case dispatcher.active <- struct{}{}:
			defer func() { <-dispatcher.active }()
		case <-ctx.Done():
			return
		}
		if err := dispatcher.run(ctx, ev); err != nil {
			fmt.Fprintf(dispatcher.errOut, "bridge dispatch error (inbox=%d): %v\n", ev.InboxID, err)
		}
	})
	return nil
}

type bridgeDelivery struct {
	cfg     Config
	client  *http.Client
	inboxID int64
	worker  string
	lease   int
}

func (delivery bridgeDelivery) post(ctx context.Context, action string, payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s/api/v1/inbox/%d/%s", delivery.cfg.URL, delivery.inboxID, action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+delivery.cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := delivery.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 65536))
	if (action == "claim" || action == "renew") && (resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusNotFound) {
		return errClaimUnavailable
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s inbox %d HTTP %d", action, delivery.inboxID, resp.StatusCode)
	}
	return nil
}

var errClaimUnavailable = errors.New("inbox already claimed or missing")

func (delivery bridgeDelivery) report(ctx context.Context, stage string) error {
	return delivery.post(ctx, "delivery", map[string]any{"stage": stage, "claimed_by": delivery.worker})
}

func (delivery bridgeDelivery) renew(ctx context.Context, errOut io.Writer) func() {
	renewCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Duration(delivery.lease) * time.Second / 3)
		defer ticker.Stop()
		for {
			select {
			case <-renewCtx.Done():
				return
			case <-ticker.C:
				err := delivery.post(renewCtx, "renew", map[string]any{"lease_seconds": delivery.lease, "claimed_by": delivery.worker})
				if errors.Is(err, errClaimUnavailable) {
					return
				}
				if err != nil && renewCtx.Err() == nil {
					fmt.Fprintf(errOut, "bridge lease renewal error: %v\n", err)
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (delivery bridgeDelivery) dispatch(ctx context.Context, ev bridgePushEvent, errOut io.Writer, run func() (string, error)) error {
	if delivery.lease <= 0 {
		delivery.lease = 300
	}
	delivery.lease = min(delivery.lease, 3600)
	delivery.worker += ":" + rand.Text()
	err := delivery.post(ctx, "claim", map[string]any{"lease_seconds": delivery.lease, "claimed_by": delivery.worker})
	if err != nil {
		if ev.onClaimError != nil && !errors.Is(err, errClaimUnavailable) {
			ev.onClaimError()
		}
		return err
	}
	if err := delivery.report(ctx, "dispatching"); err != nil {
		return err
	}
	stop := delivery.renew(ctx, errOut)
	stage, dispatchErr := run()
	stop()
	reportCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := delivery.report(reportCtx, stage); err != nil {
		return errors.Join(dispatchErr, err)
	}
	if stage == "failed" && ev.RetryCount >= 0 && ev.RetryCount < 2 && sleepWithContext(ctx, time.Second<<ev.RetryCount) {
		if err := delivery.post(ctx, "retry", map[string]any{"claimed_by": delivery.worker}); err != nil {
			return errors.Join(dispatchErr, err)
		}
	}
	return dispatchErr
}
