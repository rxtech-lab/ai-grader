package passkey

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOriginAndHandoffOwnership(t *testing.T) {
	const origin = "http://localhost:17342"
	b, err := New(t.TempDir(), origin, "launch-secret")
	if err != nil {
		t.Fatal(err)
	}
	call := func(action, id, entry, body string) (int, map[string]string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, origin+"/api/passkey/"+action, strings.NewReader(body))
		req.Header.Set("Origin", entry)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(SessionHeader, id)
		b.ServeHTTP(rec, req)
		var result map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &result)
		return rec.Code, result
	}
	if code, _ := call("session", "", "http://localhost:1", "{}"); code != 403 {
		t.Fatal("session accepted a different port")
	}
	_, d := call("session", "", origin, `{"desktop":"launch-secret"}`)
	desktop := d["session"]
	_, a := call("session", "", origin, "{}")
	actor := a["session"]
	if c, _ := call("handoff", actor, origin, "{}"); c == 200 {
		t.Fatal("browser initiated a desktop handoff")
	}
	if c, _ := call("handoff", desktop, "http://127.0.0.1:17342", "{}"); c == 200 {
		t.Fatal("noncanonical origin issued a ticket")
	}
	_, h := call("handoff", desktop, origin, "{}")
	ticket := strings.TrimPrefix(h["url"], origin+"/passkey#")
	body := `{"ticket":"` + ticket + `"}`
	if code, _ := call("claim", actor, origin, body); code != 200 {
		t.Fatal("single-use claim failed")
	}
	if code, _ := call("claim", actor, origin, body); code == 200 {
		t.Fatal("ticket replay accepted")
	}
	if code, _ := call("complete", actor, origin, "{}"); code == 200 {
		t.Fatal("foreign session completed handoff")
	}
	if code, obj := call("complete", desktop, origin, "{}"); code != 200 || obj["action"] != "waiting" {
		t.Fatal("owner cannot poll pending assertion")
	}
	_, _ = call("abandon", actor, origin, "{}")
	if code, _ := call("complete", desktop, origin, "{}"); code == 200 {
		t.Fatal("canceled handoff was still pending")
	}
	_, _ = call("handoff", desktop, origin, "{}")
	for k, ticket := range b.tickets {
		ticket.expires = time.Now().Add(-time.Second)
		b.tickets[k] = ticket
	}
	b.prune(time.Now())
	if len(b.tickets) != 0 {
		t.Fatal("expired ticket retained")
	}
	_, _ = call("begin", desktop, origin, "{}")
	if err := b.Reset(); err != nil {
		t.Fatal(err)
	}
	if len(b.flows) != 0 || len(b.tickets) != 0 {
		t.Fatal("reset left a pending ceremony")
	}
}
