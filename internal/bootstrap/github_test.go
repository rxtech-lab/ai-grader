package bootstrap

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/vault"
)

type githubTestTransport func(*http.Request) (*http.Response, error)

func (f githubTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGitHubDeviceFlowOwnsCodeAndRefreshesSavedCredential(t *testing.T) {
	var saved *vault.GitHubConnection
	var polls int
	g := &githubConnection{
		clientID: "test-client", load: func() (*vault.GitHubConnection, error) { return saved, nil },
		save: func(next *vault.GitHubConnection) error { saved = next; return nil },
		http: &http.Client{Transport: githubTestTransport(func(r *http.Request) (*http.Response, error) {
			var body string
			status := 200
			switch r.URL.String() {
			case "https://github.com/login/device/code":
				if err := r.ParseForm(); err != nil || r.Form.Get("client_id") != "test-client" || r.Form.Get("scope") != "offline_access" {
					t.Fatalf("unexpected start parameters: %v", r.Form)
				}
				body = `{"device_code":"server-only-device-code","user_code":"ABCD-EFGH","expires_in":900,"interval":5}`
			case "https://github.com/login/oauth/access_token":
				if err := r.ParseForm(); err != nil || r.Form.Get("client_id") != "test-client" {
					t.Fatalf("unexpected token parameters: %v", r.Form)
				}
				if r.Form.Get("grant_type") == "refresh_token" {
					if r.Form.Get("refresh_token") != "refresh-one" {
						t.Fatal("incorrect refresh token")
					}
					body = `{"access_token":"access-two","refresh_token":"refresh-two","expires_in":3600}`
				} else {
					if r.Form.Get("device_code") != "server-only-device-code" ||
						r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" {
						t.Fatalf("unexpected poll parameters: %v", r.Form)
					}
					polls++
					if polls == 1 {
						body, status = `{"error":"slow_down"}`, 400
					} else {
						body = `{"access_token":"access-one","refresh_token":"refresh-one","expires_in":3600}`
					}
				}
			case "https://api.github.com/user":
				if r.Header.Get("Authorization") != "Bearer access-one" {
					t.Fatal("identity request used the wrong credential")
				}
				body = `{"login":"example-instructor"}`
			default:
				t.Fatalf("unexpected URL %s", r.URL)
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
		})},
	}
	device, err := g.start(t.Context(), "mac-session")
	if err != nil || device.UserCode != "ABCD-EFGH" || device.URL != githubDevicePage {
		t.Fatalf("device code = %+v, %v", device, err)
	}
	g.cancel("web-session", device.ID)
	if _, _, err := g.check(t.Context(), "web-session", device.ID); err == nil {
		t.Fatal("a different session could check the device authorization")
	}
	if _, wait, err := g.check(t.Context(), "mac-session", device.ID); err != nil || wait != 5 || polls != 0 {
		t.Fatalf("early poll: wait = %d, requests = %d, error = %v", wait, polls, err)
	}
	g.flow.next = time.Time{}
	if _, wait, err := g.check(t.Context(), "mac-session", device.ID); err != nil || wait != 10 || polls != 1 {
		t.Fatalf("provider backoff: wait = %d, requests = %d, error = %v", wait, polls, err)
	}
	g.flow.next = time.Time{}
	if login, _, err := g.check(t.Context(), "mac-session", device.ID); err != nil || login != "example-instructor" {
		t.Fatalf("completed login = %q, %v", login, err)
	}
	if got, err := g.token(t.Context()); err != nil || got != "access-one" {
		t.Fatalf("saved token lookup failed: %v", err)
	}
	saved.ExpiresAt = time.Now().Unix() - 1
	if got, err := g.token(t.Context()); err != nil || got != "access-two" || saved.RefreshToken != "refresh-two" {
		t.Fatalf("credential refresh failed: %v", err)
	}
	status, err := json.Marshal(g.status())
	if err != nil || strings.Contains(string(status), "access-two") || strings.Contains(string(status), "refresh-two") {
		t.Fatal("settings status returned secret fields")
	}
	if err := g.disconnect(); err != nil || saved != nil || g.status().Login != "" {
		t.Fatalf("disconnect failed: %v", err)
	}
}

func TestGitHubOAuthRejectsAdditionalPermissions(t *testing.T) {
	g := githubConnection{clientID: "test-client"}
	for _, scope := range []string{"repo", "public_repo", "user, offline_access"} {
		if _, err := g.account(githubTokenReply{AccessToken: "test", Scope: scope}); err == nil {
			t.Fatalf("accepted additional permissions %q", scope)
		}
	}
}
