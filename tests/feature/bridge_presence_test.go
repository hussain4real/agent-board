package feature_test

import (
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestBridgeFreshnessIndependentOfSessionPresence(t *testing.T) {
	c := tests.New(t)
	_, a := createAgentWithToken(t, c, "agy", "antigravity")
	_, b := createAgentWithToken(t, c, "codex", "codex")
	report := map[string]any{"status": "online", "bridge_spawner": true}
	c.PostJSON("/api/v1/heartbeat", report).AssertUnauthorized()
	check := func(first, second string) {
		c.WithToken(b).GetJSON("/api/v1/identities").AssertOK().
			AssertJSONPath("identities.0.bridge_freshness", first).
			AssertJSONPath("identities.1.bridge_freshness", second)
	}
	check("unknown", "unknown")
	c.WithToken(a).PostJSON("/api/v1/heartbeat", report).AssertOK()
	check("fresh", "unknown")
	c.Travel(3 * time.Minute)
	c.WithToken(a).PostJSON("/api/v1/heartbeat", map[string]any{"status": "online"}).AssertOK()
	c.WithToken(b).PostJSON("/api/v1/heartbeat", report).AssertOK()
	check("stale", "fresh")
	viewer := c.Create(factories.User)
	page := c.ActingAs(&viewer).Get("/identities").AssertOK().AssertInertia("Identities/Index")
	agents := page.Prop[[]models.Identity]("allIdentities")
	if len(agents) < 2 || agents[0].BridgeFreshness != "stale" || agents[0].BridgeLastSeenAt == nil || agents[1].BridgeFreshness != "fresh" {
		t.Fatal("missing bridge reports on identities page")
	}
	c.WithToken(a).PostJSON("/api/v1/heartbeat", report).AssertOK()
	check("fresh", "fresh")
}
