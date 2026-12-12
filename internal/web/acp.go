package web

import (
	"errors"
	"net/http"

	"github.com/sirily11/ai-grader/internal/agent"
)

// AgentHandler serves installation-level agent runtime updates and ACP client
// management endpoints (registry browsing, download, sign in, sign out).
func AgentHandler(runtimes *agent.RuntimeManager) http.Handler {
	mux := http.NewServeMux()
	requireRuntimes := func() error {
		if runtimes == nil {
			return httpError(http.StatusServiceUnavailable, "agent runtime management is unavailable")
		}
		return nil
	}
	requireACP := func() error {
		if runtimes == nil || runtimes.ACP == nil {
			return httpError(http.StatusServiceUnavailable, "ACP client management is unavailable")
		}
		return nil
	}

	mux.HandleFunc("GET /api/agents/runtimes", handle(func(r *http.Request, _ none) (any, error) {
		if err := requireRuntimes(); err != nil {
			return nil, err
		}
		refresh := r.URL.Query().Get("refresh") == "1" || r.URL.Query().Get("refresh") == "true"
		return runtimes.ListRuntimes(r.Context(), refresh), nil
	}))
	mux.HandleFunc("POST /api/agents/runtimes/{id}/update", handle(func(r *http.Request, _ none) (any, error) {
		if err := requireRuntimes(); err != nil {
			return nil, err
		}
		return runtimes.UpdateRuntime(r.Context(), r.PathValue("id"))
	}))
	mux.HandleFunc("POST /api/agents/runtimes/{id}/install", handle(func(r *http.Request, _ none) (any, error) {
		if err := requireRuntimes(); err != nil {
			return nil, err
		}
		return runtimes.InstallRuntime(r.Context(), r.PathValue("id"))
	}))

	mux.HandleFunc("GET /api/acp/clients", handle(func(r *http.Request, _ none) (any, error) {
		if err := requireACP(); err != nil {
			return nil, err
		}
		refresh := r.URL.Query().Get("refresh") == "1" || r.URL.Query().Get("refresh") == "true"
		return runtimes.ACP.ListClients(r.Context(), refresh), nil
	}))
	mux.HandleFunc("POST /api/acp/clients/{id}/install", handle(func(r *http.Request, _ none) (any, error) {
		if err := requireACP(); err != nil {
			return nil, err
		}
		return runtimes.ACP.Install(r.Context(), r.PathValue("id"))
	}))
	mux.HandleFunc("POST /api/acp/clients/{id}/update", handle(func(r *http.Request, _ none) (any, error) {
		if err := requireACP(); err != nil {
			return nil, err
		}
		info, msg, err := runtimes.ACP.Update(r.Context(), r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		return map[string]any{"client": info, "message": msg}, nil
	}))
	mux.HandleFunc("DELETE /api/acp/clients/{id}", handle(func(r *http.Request, _ none) (any, error) {
		if err := requireACP(); err != nil {
			return nil, err
		}
		if err := runtimes.ACP.Uninstall(r.Context(), r.PathValue("id")); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil
	}))
	mux.HandleFunc("GET /api/acp/clients/{id}/auth", handle(func(r *http.Request, _ none) (any, error) {
		if err := requireACP(); err != nil {
			return nil, err
		}
		return runtimes.ACP.ProbeAuth(r.Context(), r.PathValue("id"))
	}))
	mux.HandleFunc("POST /api/acp/clients/{id}/signin", handle(func(r *http.Request, in agent.ACPSignInRequest) (any, error) {
		if err := requireACP(); err != nil {
			return nil, err
		}
		return runtimes.ACP.SignIn(r.Context(), r.PathValue("id"), in)
	}))
	mux.HandleFunc("POST /api/acp/clients/{id}/signout", handle(func(r *http.Request, _ none) (any, error) {
		if err := requireACP(); err != nil {
			return nil, err
		}
		return runtimes.ACP.SignOut(r.Context(), r.PathValue("id"))
	}))

	// Helpful error for unknown ACP routes.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, errors.New("unknown agent operation"))
	})
	return guard(mux)
}
