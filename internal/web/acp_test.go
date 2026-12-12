package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sirily11/ai-grader/internal/agent"
)

func TestAgentHandlerEndpoints(t *testing.T) {
	acpMgr, err := agent.NewACPManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Point registry at an unreachable localhost port or mock server so offline behavior is fast.
	regSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(agent.ACPRegistry{Version: "1.0.0", Agents: []agent.ACPRegistryAgent{}})
	}))
	defer regSrv.Close()
	acpMgr.SetRegistryURL(regSrv.URL)
	acpMgr.SetHTTPClient(regSrv.Client())

	runtimes := agent.NewRuntimeManager("nonexistent-codex-bin", "nonexistent-claude-bin", acpMgr)
	handler := AgentHandler(runtimes)

	// GET /api/acp/clients returns first-class Google Antigravity.
	req := httptest.NewRequest(http.MethodGet, "http://localhost:7420/api/acp/clients", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/acp/clients status=%d body=%s", rec.Code, rec.Body.String())
	}
	var snap agent.ACPClientsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Clients) == 0 || snap.Clients[0].ID != agent.AntigravityClientID || !snap.Clients[0].FirstClass {
		t.Fatalf("expected first-class Google Antigravity, got %+v", snap.Clients)
	}

	// GET /api/agents/runtimes lists codex, claude, and antigravity.
	req = httptest.NewRequest(http.MethodGet, "http://localhost:7420/api/agents/runtimes", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/agents/runtimes status=%d body=%s", rec.Code, rec.Body.String())
	}
	var list []agent.RuntimeStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) < 3 || list[0].ID != "codex" || list[1].ID != "claude" || list[2].ID != agent.AntigravityClientID {
		t.Fatalf("unexpected runtimes list: %+v", list)
	}

	// POST /api/acp/clients/unknown/signin rejects unknown client cleanly.
	req = httptest.NewRequest(http.MethodPost, "http://localhost:7420/api/acp/clients/not-installed/signin", bytes.NewReader([]byte(`{"methodId":"oauth"}`)))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for uninstalled client signin, got %d body=%s", rec.Code, rec.Body.String())
	}
}
