package setup

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Vault cleanup can be interrupted or blocked by an OS prompt. The SQL
// records survive both a helper crash and a temporary keyring outage.
func (c *Cache) Cleanup(ctx context.Context, v Vault) error {
	rows, err := c.db.QueryContext(ctx, "SELECT vault_ref FROM retired")
	if err != nil {
		return err
	}
	var refs []string
	for rows.Next() {
		var ref string
		if err = rows.Scan(&ref); err != nil {
			rows.Close()
			return err
		}
		refs = append(refs, ref)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, ref := range refs {
		var retained bool
		if err = c.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM routes WHERE vault_ref=?)", ref).Scan(&retained); err != nil {
			return err
		}
		if !retained {
			if err = v.Remove(ctx, ref); err != nil && !errors.Is(err, ErrMissing) {
				return err
			}
		}
		if _, err = c.db.ExecContext(ctx, "DELETE FROM retired WHERE vault_ref=?", ref); err != nil {
			return err
		}
	}
	return nil
}

// Only pre-dispatch failures are eligible for retry. This check keeps the
// supervisor from waking itself continuously during a persisted backoff.
func (c *Cache) AttemptWindow(ctx context.Context, j Job, now time.Time) (bool, time.Duration, error) {
	var stage string
	var retries int
	var updated, route int64
	err := c.db.QueryRowContext(ctx, "SELECT stage,failures,updated_at,route_id FROM attempts WHERE job_id=?", j.ID).
		Scan(&stage, &retries, &updated, &route)
	if errors.Is(err, sql.ErrNoRows) {
		return true, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	if stage != "retry" || retries >= 5 || retries < 0 || route != j.RouteID {
		return false, 0, nil
	}
	wait := time.UnixMilli(updated).Add(time.Second << retries).Sub(now)
	return wait <= 0, max(wait, 0), nil
}
