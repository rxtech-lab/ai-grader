package repository

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestConnectingGitHubUsesAuthenticatedQuota(t *testing.T) {
	var token string
	g := &githubClient{
		source:     func(context.Context) (string, error) { return token, nil },
		retryAfter: map[[32]byte]time.Time{sha256.Sum256(nil): time.Now().Add(time.Hour)},
		http: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host == "github.com" {
				if req.Header.Get("Authorization") != "" {
					t.Fatal("sent a credential to the Git transport")
				}
				return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
			}
			if req.Header.Get("Authorization") != "Bearer connected" {
				t.Fatal("did not use the connected GitHub credential")
			}
			body := `{"type":"dir","entries":[]}`
			if req.URL.Path == "/repos/school/hand-in" {
				body = `{"visibility":"public"}`
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})},
	}
	g.git = g.http
	read := func() error {
		_, err := (Reader{"school/hand-in"}).read(t.Context(), []byte(`{"repository":"school/hand-in","path":""}`), g)
		return err
	}
	if err := read(); err == nil || !strings.Contains(err.Error(), "rate limit") {
		t.Fatalf("anonymous quota was not blocked: %v", err)
	}
	token = "connected"
	if err := read(); err != nil {
		t.Fatalf("anonymous cooldown blocked authenticated lookup: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://github.com/school/hand-in.git/git-upload-pack", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := g.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

func TestGitHubAPIRateLimitStopsReadsAndRefLookups(t *testing.T) {
	reset := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	calls := 0
	g := &githubClient{http: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != apiHost || req.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected request %s", req.URL)
		}
		if calls > 1 {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"type":"dir","entries":[]}`))}, nil
		}
		return &http.Response{StatusCode: http.StatusForbidden, Status: "403 Forbidden", Header: http.Header{
			"X-Ratelimit-Remaining": {"0"},
			"X-Ratelimit-Reset":     {strconv.FormatInt(reset.Unix(), 10)},
		}, Body: http.NoBody}, nil
	})}}
	repos := Reader{"school/first", "school/second"}
	for _, args := range []string{
		`{"repository":"school/first","path":""}`,
		`{"repository":"school/first","path":"README.md"}`,
		`{"repository":"school/second","path":""}`,
	} {
		_, err := repos.read(t.Context(), []byte(args), g)
		if err == nil || !strings.Contains(err.Error(), reset.Format("15:04:05 UTC")) {
			t.Fatalf("expected retry time %s, got %v", reset, err)
		}
	}
	if _, err := resolveCommit(t.Context(), g, "school/second", "HEAD"); err == nil || !strings.Contains(err.Error(), "rate limit") {
		t.Fatalf("ref lookup during rate limit: %v", err)
	}
	if calls != 1 {
		t.Fatalf("GitHub received %d calls during one rate-limit window", calls)
	}
	g.retryAfter[sha256.Sum256(nil)] = time.Now().Add(-time.Second)
	if _, err := repos.read(t.Context(), []byte(`{"repository":"school/first","path":""}`), g); err != nil || calls != 2 {
		t.Fatalf("read did not resume after reset: %v, %d requests", err, calls)
	}
}

func TestGitHubRateLimitHeadersAndSecondaryResponse(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for _, tt := range []struct {
		name             string
		status           int
		retryAfter, body string
		remaining, reset string
		wait             time.Duration
	}{
		{name: "permission denied", status: 403, body: `{"message":"Resource not accessible"}`},
		{name: "secondary limit", status: 403, body: `{"message":"You have exceeded a secondary rate limit"}`, wait: time.Minute},
		{name: "retry after", status: 429, retryAfter: "120", wait: 2 * time.Minute},
		{name: "last successful request", status: 200, remaining: "0", reset: "1800000300", wait: 5 * time.Minute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: tt.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tt.body))}
			resp.Header.Set("Retry-After", tt.retryAfter)
			resp.Header.Set("X-RateLimit-Remaining", tt.remaining)
			resp.Header.Set("X-RateLimit-Reset", tt.reset)
			var want time.Time
			if tt.wait > 0 {
				want = now.Add(tt.wait)
			}
			if got := rateLimitUntil(resp, now); !got.Equal(want) {
				t.Fatalf("cooldown = %v, want %v", got, want)
			}
		})
	}
}

func TestGitHubTokenOnlyReadsPublicRepositoryContents(t *testing.T) {
	for _, visibility := range []string{"public", "private", "internal", ""} {
		t.Run(visibility, func(t *testing.T) {
			calls := 0
			g := &githubClient{token: "fixture", http: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Host != apiHost || req.Header.Get("Authorization") != "Bearer fixture" {
					t.Fatalf("unexpected request %s", req.URL)
				}
				var body string
				switch req.URL.Path {
				case "/repos/school/hand-in":
					body = fmt.Sprintf(`{"visibility":%q}`, visibility)
				case "/repos/school/hand-in/contents/README.md":
					body = `{"type":"file","content":"aGk=","encoding":"base64"}`
				default:
					t.Fatalf("unexpected request %s", req.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}}
			got, err := (Reader{"school/hand-in"}).read(t.Context(), []byte(`{"repository":"school/hand-in","path":"README.md"}`), g)
			if visibility == "public" {
				if err != nil || got != "hi" || calls != 2 {
					t.Fatalf("public file read returned %q, %v after %d calls", got, err, calls)
				}
			} else if err == nil || got != "" || calls != 1 {
				t.Fatalf("non-public file read returned %q, %v after %d calls", got, err, calls)
			}
		})
	}
}
