package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorChecksBindingsAndRedactsFailures(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Agent-Board-Probe") != "doctor" {
			t.Errorf("missing diagnostic marker on %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "private-server-output", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/me":
			w.Write([]byte(`{"identity":{"id":1,"handle":"worker","status":"online"}}`))
		case "/api/v1/projects/demo/agents":
			w.Write([]byte(`{"agents":[{"identity_id":1,"status":"online","delivery_status":"local_spawner"}]}`))
		case "/mcp":
			if r.Method != http.MethodPost {
				t.Error("expected MCP POST")
			}
			w.Write([]byte(`{"result":{"tools":[{"name":"board_whoami"},{"name":"board_get_thread"},{"name":"board_post_message"},{"name":"board_ack_inbox"},{"name":"board_update_thread"}]}}`))
		default:
			t.Errorf("unexpected URL %s", r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("HOME", dir)
	t.Setenv("AGENT_BOARD_URL", server.URL)
	t.Setenv("AGENT_BOARD_TOKEN", "test-token")
	config := filepath.Join(dir, "projects.json")
	raw, _ := json.Marshal(ProjectsConfig{Projects: map[string]ProjectRoute{"demo": {Dir: dir, Target: "stdout"}}})
	if err := os.WriteFile(config, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	args := []string{"--projects", config, "--json"}
	if err := cmdDoctor(args, &output); err != nil {
		t.Fatalf("%v: %s", err, output.String())
	}
	var result struct {
		OK     bool          `json:"ok"`
		Checks []doctorCheck `json:"checks"`
	}
	if err := json.Unmarshal(output.Bytes(), &result); err != nil || !result.OK || len(result.Checks) != 7 {
		t.Fatalf("unexpected doctor report %s", output.String())
	}
	if strings.Contains(output.String(), "test-token") {
		t.Fatal("printed token")
	}
	output.Reset()
	t.Setenv("AGENT_BOARD_TOKEN", "invalid-token")
	if err := cmdDoctor(args, &output); err == nil || strings.Contains(output.String(), "private-server-output") || strings.Contains(output.String(), "invalid-token") {
		t.Fatalf("unsafe error output %s", output.String())
	}
}

func TestBridgeOfflineHeartbeatAndClosingPrompt(t *testing.T) {
	requests := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Status   string   `json:"status"`
			Projects []string `json:"projects"`
		}
		if r.URL.Path != "/api/v1/heartbeat" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test-token" || json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload.Projects) != 1 || payload.Projects[0] != "demo" {
			t.Error("bad shutdown heartbeat")
		}
		requests <- payload.Status
	}))
	defer server.Close()
	offlineHeartbeat(Config{URL: server.URL, Token: "test-token"}, server.Client(), []string{"demo"})
	select {
	case status := <-requests:
		if status != "offline" {
			t.Fatal(status)
		}
	default:
		t.Fatal("heartbeat missing")
	}
	prompt := buildWakeupPrompt(bridgePushEvent{ThreadID: 10, MessageID: 11, InboxID: 12})
	if !strings.Contains(prompt, "do not reply") || !strings.Contains(prompt, "reply_to_message_id: 11") || !strings.Contains(prompt, "inbox_id: 12") {
		t.Fatal("missing closing confirmation or reply instructions")
	}
}
