package bootstrap

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/sirily11/ai-grader/internal/passkey"
	"github.com/sirily11/ai-grader/internal/vault"
)

const githubDevicePage = "https://github.com/login/device"

type githubConnection struct {
	clientID string
	fallback bool
	http     *http.Client
	load     func() (*vault.GitHubConnection, error)
	save     func(*vault.GitHubConnection) error

	mu   sync.Mutex
	flow *githubDevice
}

type githubDevice struct {
	id, owner, code, userCode string
	expires, next             time.Time
	interval                  time.Duration
}

type githubStatus struct {
	Configured bool   `json:"configured"`
	Unlocked   bool   `json:"unlocked"`
	Login      string `json:"login,omitempty"`
	Source     string `json:"source,omitempty"`
}

type githubDeviceCode struct {
	ID       string `json:"id"`
	UserCode string `json:"userCode"`
	URL      string `json:"url"`
	RetryIn  int    `json:"retryIn"`
}

type githubTokenReply struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
}

// ConfigureGitHub enables the installation-wide GitHub settings before the service starts.
func (a *App) ConfigureGitHub(clientID string, fallback bool) {
	a.github = &githubConnection{
		clientID: strings.TrimSpace(clientID), fallback: fallback,
		http: &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		load: func() (saved *vault.GitHubConnection, err error) {
			err = a.auth.WithOpen(func(v *vault.Opened) error {
				saved = v.Contents.GitHub
				return nil
			})
			return
		},
		save: func(account *vault.GitHubConnection) error {
			return a.auth.WithOpen(func(v *vault.Opened) error {
				next := v.Contents
				next.GitHub = account
				return v.Save(a.dir, next)
			})
		},
	}
}

// GitHubToken returns the saved account's current access token for host repository requests.
func (a *App) GitHubToken(ctx context.Context) (string, error) {
	if a.github == nil {
		return "", nil
	}
	return a.github.token(ctx)
}

func (g *githubConnection) status() githubStatus {
	account, err := g.load()
	status := githubStatus{Configured: g.clientID != "", Unlocked: err == nil}
	if g.fallback {
		status.Source = "environment"
	}
	if account != nil {
		status.Login, status.Source = account.Login, "oauth"
	}
	return status
}

func (g *githubConnection) start(ctx context.Context, owner string) (githubDeviceCode, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if g.flow != nil && now.Before(g.flow.expires) {
		if g.flow.owner != owner {
			return githubDeviceCode{}, errors.New("GitHub sign-in is in progress in another Grader window")
		}
		return g.flow.display(now), nil
	}
	var response struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		ExpiresIn  int    `json:"expires_in"`
		Interval   int    `json:"interval"`
	}
	err := g.form(ctx, "/login/device/code", url.Values{"scope": {"offline_access"}}, &response)
	if err != nil {
		return githubDeviceCode{}, err
	}
	if response.DeviceCode == "" || response.UserCode == "" || response.ExpiresIn <= 0 || response.ExpiresIn > 3600 {
		return githubDeviceCode{}, errors.New("GitHub did not issue a device code; check the OAuth Client ID and Device Flow setting")
	}
	now = time.Now()
	interval := time.Duration(max(5, response.Interval)) * time.Second
	g.flow = &githubDevice{
		id: rand.Text(), owner: owner, code: response.DeviceCode, userCode: response.UserCode,
		expires: now.Add(time.Duration(response.ExpiresIn) * time.Second), next: now.Add(interval), interval: interval,
	}
	return g.flow.display(now), nil
}

func (d *githubDevice) display(now time.Time) githubDeviceCode {
	return githubDeviceCode{ID: d.id, UserCode: d.userCode, URL: githubDevicePage,
		RetryIn: max(1, int((d.next.Sub(now)+time.Second-1)/time.Second))}
}

func (g *githubConnection) check(ctx context.Context, owner, id string) (string, int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.flow
	if d == nil || d.id != id || d.owner != owner {
		return "", 0, errors.New("start GitHub sign-in again")
	}
	now := time.Now()
	if !now.Before(d.expires) {
		g.flow = nil
		return "", 0, errors.New("the GitHub code expired; start sign-in again")
	}
	if now.Before(d.next) {
		return "", d.display(now).RetryIn, nil
	}
	d.next = now.Add(d.interval)
	var reply githubTokenReply
	// Once a device grant is exchanged, finish saving it even if the browser closes.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	if err := g.form(ctx, "/login/oauth/access_token", url.Values{
		"device_code": {d.code}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"},
	}, &reply); err != nil {
		return "", 0, err
	}
	switch reply.Error {
	case "slow_down":
		d.interval += 5 * time.Second
		fallthrough
	case "authorization_pending":
		now = time.Now()
		d.next = now.Add(d.interval)
		return "", d.display(now).RetryIn, nil
	case "access_denied":
		g.flow = nil
		return "", 0, errors.New("GitHub sign-in was declined")
	case "expired_token":
		g.flow = nil
		return "", 0, errors.New("the GitHub code expired; start sign-in again")
	}
	g.flow = nil
	account, err := g.account(reply)
	if err != nil {
		return "", 0, err
	}
	account.Login, err = g.login(ctx, account.AccessToken)
	if err != nil {
		return "", 0, err
	}
	if err := g.save(account); err != nil {
		return "", 0, err
	}
	return account.Login, 0, nil
}

func (g *githubConnection) cancel(owner, id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.flow != nil && g.flow.id == id && g.flow.owner == owner {
		g.flow = nil
	}
}

func (g *githubConnection) clearFlow() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.flow = nil
}

func (g *githubConnection) disconnect() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.save(nil); err != nil {
		return err
	}
	g.flow = nil
	return nil
}

func (g *githubConnection) token(ctx context.Context) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	account, err := g.load()
	if err != nil || account == nil { // A locked vault can still use an explicit environment token.
		return "", nil
	}
	if account.ExpiresAt == 0 || time.Now().Unix()+30 < account.ExpiresAt {
		return account.AccessToken, nil
	}
	if account.RefreshToken == "" || account.ClientID != g.clientID || g.clientID == "" {
		return "", errors.New("the GitHub connection expired; reconnect GitHub in Settings")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	var reply githubTokenReply
	err = g.form(ctx, "/login/oauth/access_token", url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {account.RefreshToken},
	}, &reply)
	if err != nil {
		return "", err
	}
	next, err := g.account(reply)
	if err != nil {
		return "", errors.New("the GitHub connection expired; reconnect GitHub in Settings")
	}
	next.Login = account.Login
	if err = g.save(next); err != nil {
		return "", err
	}
	return next.AccessToken, nil
}

func (g *githubConnection) account(reply githubTokenReply) (*vault.GitHubConnection, error) {
	if reply.Error != "" || reply.AccessToken == "" {
		return nil, errors.New("GitHub could not authorize this connection; start sign-in again")
	}
	for scope := range strings.FieldsSeq(strings.ReplaceAll(reply.Scope, ",", " ")) {
		if scope != "offline_access" {
			return nil, errors.New("GitHub authorized additional permissions; use an OAuth app dedicated to public repository grading")
		}
	}
	account := &vault.GitHubConnection{ClientID: g.clientID, AccessToken: reply.AccessToken, RefreshToken: reply.RefreshToken}
	if reply.ExpiresIn > 0 {
		account.ExpiresAt = time.Now().Unix() + int64(reply.ExpiresIn)
	}
	return account, nil
}

func (g *githubConnection) login(ctx context.Context, token string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/user", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	var profile struct{ Login string }
	if err := g.json(req, &profile); err != nil {
		return "", err
	}
	if profile.Login == "" {
		return "", errors.New("GitHub did not identify the signed-in account")
	}
	return profile.Login, nil
}

func (g *githubConnection) form(ctx context.Context, path string, values url.Values, out any) error {
	values.Set("client_id", g.clientID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://github.com"+path, strings.NewReader(values.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return g.json(req, out)
}

func (g *githubConnection) json(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := g.http.Do(req)
	if err != nil {
		return errors.New("could not reach GitHub; try again")
	}
	defer resp.Body.Close()
	if reply, ok := out.(*githubTokenReply); ok && resp.StatusCode == http.StatusBadRequest {
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(reply) == nil && reply.Error != "" {
			return nil
		}
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub returned HTTP %d during sign-in", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(out); err != nil {
		return errors.New("GitHub returned an invalid sign-in response")
	}
	return nil
}

func (a *App) githubSettings(w http.ResponseWriter, r *http.Request) {
	g := a.github
	if g == nil {
		if r.Method == "GET" && r.URL.Path == "/api/github" {
			jsonResponse(w, 200, githubStatus{})
		} else {
			failure(w, 409, "GitHub settings are unavailable")
		}
		return
	}
	p := r.URL.Path
	if r.Method == "GET" && p == "/api/github" {
		jsonResponse(w, 200, g.status())
		return
	}
	status := g.status()
	if !status.Unlocked {
		failure(w, 409, "unlock saved connections before connecting GitHub")
		return
	}
	owner := r.Header.Get(passkey.SessionHeader)
	var err error
	switch {
	case r.Method == "POST" && p == "/api/github/device":
		if !status.Configured {
			failure(w, 409, "configure AI Grader's GitHub OAuth Client ID first")
			return
		}
		var code githubDeviceCode
		code, err = g.start(r.Context(), owner)
		if err == nil {
			jsonResponse(w, 200, code)
		}
	case r.Method == "POST" && (p == "/api/github/device/check" || p == "/api/github/device/cancel"):
		var request struct{ ID string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&request) != nil || request.ID == "" {
			failure(w, 400, "missing GitHub device sign-in ID")
			return
		}
		if p == "/api/github/device/cancel" {
			g.cancel(owner, request.ID)
			jsonResponse(w, 200, struct{}{})
			return
		}
		var login string
		var retry int
		login, retry, err = g.check(r.Context(), owner, request.ID)
		if err == nil {
			jsonResponse(w, 200, struct {
				Login   string `json:"login,omitempty"`
				RetryIn int    `json:"retryIn,omitempty"`
			}{login, retry})
		}
	case r.Method == "DELETE" && p == "/api/github":
		err = g.disconnect()
		if err == nil {
			jsonResponse(w, 200, g.status())
		}
	default:
		failure(w, 404, "unknown GitHub settings operation")
		return
	}
	if err != nil {
		failure(w, 400, err.Error())
	}
}
