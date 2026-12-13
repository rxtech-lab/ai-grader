package repository

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const apiHost = "api.github.com"

type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

var github = &githubClient{
	http: client,
	git:  &http.Client{Timeout: 5 * time.Minute, CheckRedirect: client.CheckRedirect},
}

// ConfigureGitHubToken sets the optional REST credential before grading starts.
func ConfigureGitHubToken(token string) {
	github.token = strings.TrimSpace(token)
}

// SetGitHubTokenSource connects the installation's token store before serving.
func SetGitHubTokenSource(source func(context.Context) (string, error)) { github.source = source }

// githubClient shares REST rate-limit information across grading workers. The
// Git smart HTTP endpoint is separate and always receives unauthenticated requests.
type githubClient struct {
	http   *http.Client
	git    *http.Client
	token  string
	source func(context.Context) (string, error)

	mu         sync.Mutex
	retryAfter map[[32]byte]time.Time
}

func (g *githubClient) Do(req *http.Request) (*http.Response, error) {
	if req.URL.Host != apiHost || req.URL.Scheme != "https" {
		return g.git.Do(req)
	}
	token := g.token
	if g.source != nil {
		connected, err := g.source(req.Context())
		if err != nil {
			return nil, err
		}
		if connected != "" {
			token = connected
		}
	}
	key := sha256.Sum256([]byte(token))
	if token != "" {
		// Contents and ref lookups may use a token only after verifying repository visibility.
		parts := strings.SplitN(req.URL.Path, "/", 5)
		if len(parts) < 5 || parts[1] != "repos" {
			return nil, errors.New("invalid GitHub repository lookup")
		}
		name := parts[2] + "/" + parts[3]
		metadata, err := http.NewRequestWithContext(req.Context(), http.MethodGet, "https://"+apiHost+"/repos/"+name, nil)
		if err != nil {
			return nil, err
		}
		resp, err := g.rest(metadata, token, key)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		var repo struct{ Visibility string }
		if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&repo); err != nil {
			return nil, errors.New("could not verify the submitted GitHub repository's visibility")
		}
		if repo.Visibility != "public" {
			return nil, errors.New("the submitted GitHub repository must be public; use any uploaded source files")
		}
	}
	return g.rest(req, token, key)
}

func (g *githubClient) rest(req *http.Request, token string, key [32]byte) (*http.Response, error) {
	g.mu.Lock()
	retryAfter := g.retryAfter[key]
	g.mu.Unlock()
	if time.Now().Before(retryAfter) {
		return nil, rateLimitError(retryAfter)
	}
	if token != "" {
		req = req.Clone(req.Context())
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	until := rateLimitUntil(resp, now)
	if until.After(now) {
		g.mu.Lock()
		if g.retryAfter == nil {
			g.retryAfter = make(map[[32]byte]time.Time)
		}
		maps.DeleteFunc(g.retryAfter, func(_ [32]byte, retry time.Time) bool { return !retry.After(now) })
		if until.After(g.retryAfter[key]) {
			g.retryAfter[key] = until
		}
		until = g.retryAfter[key]
		g.mu.Unlock()
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	resp.Body.Close()
	if !until.IsZero() && (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests) {
		return nil, rateLimitError(until)
	}
	return nil, fmt.Errorf("GitHub returned %s for %s", resp.Status, req.URL.Path)
}

func rateLimitUntil(resp *http.Response, now time.Time) time.Time {
	var until time.Time
	exhausted := resp.Header.Get("X-RateLimit-Remaining") == "0"
	if exhausted {
		if seconds, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			until = time.Unix(seconds, 0)
		}
	}
	limited := resp.StatusCode == http.StatusTooManyRequests || (exhausted && resp.StatusCode == http.StatusForbidden)
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		if delay, err := time.ParseDuration(resp.Header.Get("Retry-After") + "s"); err == nil && delay >= 0 {
			limited = true
			if retry := now.Add(delay); retry.After(until) {
				until = retry
			}
		}
	}
	if resp.StatusCode == http.StatusForbidden && !limited {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		limited = strings.Contains(strings.ToLower(string(body)), "secondary rate limit")
	}
	if limited && !until.After(now) {
		return now.Add(time.Minute)
	}
	return until
}

func rateLimitError(retryAfter time.Time) error {
	return fmt.Errorf("GitHub API rate limit reached. Retry grading after %s. Do not retry GitHub API reads during this attempt; use uploaded evidence and state what could not be verified", retryAfter.UTC().Format("15:04:05 UTC on 2006-01-02"))
}
