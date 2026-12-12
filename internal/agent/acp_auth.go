package agent

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// ProbeAuth inspects the ACP client's authentication status and supported auth methods.
func (m *ACPManager) ProbeAuth(ctx context.Context, id string) (ACPClientInfo, error) {
	if !acpIDPattern.MatchString(id) {
		return ACPClientInfo{}, fmt.Errorf("invalid ACP client ID %q", id)
	}
	spec, err := m.ResolveLaunch(id)
	if err != nil {
		return ACPClientInfo{}, err
	}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	var methods []ACPAuthMethod
	var agentVersion string
	if conn, err := startACPConn(tctx, spec); err == nil {
		methods = conn.initResult.AuthMethods
		agentVersion = conn.initResult.AgentInfo.Version
		conn.close()
	}

	m.mu.Lock()
	cred := m.credentials[id]
	m.mu.Unlock()

	if id == AntigravityClientID {
		entry := probeAntigravityStatus(tctx, spec.Command, cred)
		if len(methods) > 0 {
			entry.methods = methods
		} else {
			entry.methods = defaultAntigravityAuthMethods()
		}
		m.mu.Lock()
		m.authCache[id] = entry
		m.mu.Unlock()
		return m.clientInfoByID(ctx, id, false)
	}

	entry := acpAuthCacheEntry{
		methods: methods,
		at:      time.Now(),
	}
	switch {
	case cred.SignedIn || len(cred.Env) > 0:
		v := true
		entry.authenticated = &v
		entry.status = "signed_in"
		entry.detail = "Signed in"
	case len(methods) == 0:
		v := true
		entry.authenticated = &v
		entry.status = "not_required"
		entry.detail = "Ready"
	default:
		v := false
		entry.authenticated = &v
		entry.status = "signed_out"
		entry.detail = "Sign in required"
	}
	m.mu.Lock()
	if agentVersion != "" {
		if inst, ok := m.installed[id]; ok && inst.Version == "" {
			inst.Version = agentVersion
			m.installed[id] = inst
			_ = m.saveInstalledLocked()
		}
	}
	m.authCache[id] = entry
	m.mu.Unlock()
	return m.clientInfoByID(ctx, id, false)
}

// SignIn authenticates an installed ACP client using the chosen method.
func (m *ACPManager) SignIn(ctx context.Context, id string, req ACPSignInRequest) (ACPClientInfo, error) {
	if !acpIDPattern.MatchString(id) {
		return ACPClientInfo{}, fmt.Errorf("invalid ACP client ID %q", id)
	}
	spec, err := m.ResolveLaunch(id)
	if err != nil {
		return ACPClientInfo{}, err
	}
	methodID := strings.TrimSpace(req.MethodID)
	apiKey := strings.TrimSpace(req.APIKey)

	if id == AntigravityClientID {
		return m.signInAntigravity(ctx, spec.Command, methodID, apiKey)
	}

	// Probe methods to understand how this client authenticates.
	info, _ := m.ProbeAuth(ctx, id)
	var chosen *ACPAuthMethod
	for i := range info.AuthMethods {
		if info.AuthMethods[i].ID == methodID || (methodID == "" && i == 0) {
			chosen = &info.AuthMethods[i]
			break
		}
	}
	if methodID == "" && chosen != nil {
		methodID = chosen.ID
	}

	if apiKey != "" || (chosen != nil && chosen.Kind == "api_key") {
		if apiKey == "" {
			return ACPClientInfo{}, errors.New("enter an API key to sign in")
		}
		envVar := strings.TrimSpace(req.EnvVar)
		if envVar == "" && chosen != nil {
			envVar = chosen.EnvVar
		}
		if envVar == "" {
			envVar = "API_KEY"
		}
		m.mu.Lock()
		m.credentials[id] = acpStoredCredential{
			MethodID: methodID,
			Env:      map[string]string{envVar: apiKey},
			SignedIn: true,
		}
		if err := m.saveCredentialsLocked(); err != nil {
			m.mu.Unlock()
			return ACPClientInfo{}, err
		}
		v := true
		m.authCache[id] = acpAuthCacheEntry{
			authenticated: &v,
			status:        "signed_in",
			detail:        "Signed in with API key",
			methods:       info.AuthMethods,
			at:            time.Now(),
		}
		m.mu.Unlock()
		return m.clientInfoByID(ctx, id, false)
	}

	if chosen != nil && chosen.Kind == "terminal" && chosen.TerminalCmd != "" {
		tctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(tctx, chosen.TerminalCmd, chosen.TerminalArgs...)
		if len(chosen.TerminalEnv) > 0 {
			env := cmd.Environ()
			for k, v := range chosen.TerminalEnv {
				env = append(env, k+"="+v)
			}
			cmd.Env = env
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			detail := firstUsefulLine(string(out))
			if detail != "" {
				return ACPClientInfo{}, fmt.Errorf("sign in failed: %s", detail)
			}
			return ACPClientInfo{}, fmt.Errorf("sign in failed: %w", err)
		}
	} else if methodID != "" {
		tctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		conn, err := startACPConn(tctx, spec)
		if err != nil {
			return ACPClientInfo{}, err
		}
		defer conn.close()
		if err := conn.call("authenticate", map[string]any{"methodId": methodID}, nil); err != nil {
			return ACPClientInfo{}, err
		}
	}

	m.mu.Lock()
	m.credentials[id] = acpStoredCredential{MethodID: methodID, SignedIn: true}
	_ = m.saveCredentialsLocked()
	v := true
	m.authCache[id] = acpAuthCacheEntry{
		authenticated: &v,
		status:        "signed_in",
		detail:        "Signed in",
		methods:       info.AuthMethods,
		at:            time.Now(),
	}
	m.mu.Unlock()
	return m.clientInfoByID(ctx, id, false)
}

func (m *ACPManager) signInAntigravity(ctx context.Context, bin, methodID, apiKey string) (ACPClientInfo, error) {
	if methodID == "" {
		methodID = "oauth-personal"
	}
	switch methodID {
	case "gemini-api-key":
		if apiKey == "" {
			return ACPClientInfo{}, errors.New("enter a Gemini API key")
		}
		m.mu.Lock()
		m.credentials[AntigravityClientID] = acpStoredCredential{
			MethodID: methodID,
			Env:      map[string]string{"GEMINI_API_KEY": apiKey},
			SignedIn: true,
		}
		if err := m.saveCredentialsLocked(); err != nil {
			m.mu.Unlock()
			return ACPClientInfo{}, err
		}
		v := true
		m.authCache[AntigravityClientID] = acpAuthCacheEntry{
			authenticated: &v,
			status:        "signed_in",
			detail:        "Signed in with Gemini API key",
			methods:       defaultAntigravityAuthMethods(),
			at:            time.Now(),
		}
		m.mu.Unlock()
		return m.clientInfoByID(ctx, AntigravityClientID, false)

	case "agent-platform":
		m.mu.Lock()
		m.credentials[AntigravityClientID] = acpStoredCredential{MethodID: methodID, SignedIn: true}
		_ = m.saveCredentialsLocked()
		v := true
		m.authCache[AntigravityClientID] = acpAuthCacheEntry{
			authenticated: &v,
			status:        "signed_in",
			detail:        "Using Gemini Enterprise Agent Platform credentials",
			methods:       defaultAntigravityAuthMethods(),
			at:            time.Now(),
		}
		m.mu.Unlock()
		return m.clientInfoByID(ctx, AntigravityClientID, false)

	default:
		// Clear any stored API key so Google OAuth is active.
		m.mu.Lock()
		delete(m.credentials, AntigravityClientID)
		_ = m.saveCredentialsLocked()
		m.mu.Unlock()

		tctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(tctx, bin, "login")
		out, err := cmd.CombinedOutput()
		if err != nil {
			detail := firstUsefulLine(string(out))
			if detail != "" {
				return ACPClientInfo{}, fmt.Errorf("Google Antigravity sign-in failed: %s", detail)
			}
			return ACPClientInfo{}, fmt.Errorf("Google Antigravity sign-in failed: %w", err)
		}
		return m.ProbeAuth(ctx, AntigravityClientID)
	}
}

// SignOut clears saved credentials and runs the client's native or ACP logout flow.
func (m *ACPManager) SignOut(ctx context.Context, id string) (ACPClientInfo, error) {
	if !acpIDPattern.MatchString(id) {
		return ACPClientInfo{}, fmt.Errorf("invalid ACP client ID %q", id)
	}
	spec, err := m.ResolveLaunch(id)
	if err != nil {
		return ACPClientInfo{}, err
	}
	if id == AntigravityClientID {
		tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		_ = exec.CommandContext(tctx, spec.Command, "logout").Run()
	} else {
		tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if conn, err := startACPConn(tctx, spec); err == nil {
			if conn.initResult.AgentCapabilities.supportsLogout() {
				if conn.call("logout", map[string]any{}, nil) != nil {
					_ = conn.call("auth/logout", map[string]any{}, nil)
				}
			}
			conn.close()
		}
	}
	m.mu.Lock()
	delete(m.credentials, id)
	_ = m.saveCredentialsLocked()
	v := false
	prev := m.authCache[id]
	m.authCache[id] = acpAuthCacheEntry{
		authenticated: &v,
		status:        "signed_out",
		detail:        "Signed out",
		methods:       prev.methods,
		at:            time.Now(),
	}
	m.mu.Unlock()
	return m.clientInfoByID(ctx, id, false)
}
