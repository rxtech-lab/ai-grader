package web

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/sirily11/ai-grader/internal/runner"
)

// ContainerHandler belongs to the installation, independent of the selected
// gradebook. The bootstrap service supplies its local administrative session
// check and exact origin guard before dispatching this handler.
func ContainerHandler(m *runner.Manager, canEnable func() bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/containers", handle(func(r *http.Request, _ none) (any, error) {
		return m.Diagnostics(r.Context())
	}))
	mux.HandleFunc("POST /api/containers/test", handle(func(r *http.Request, s runner.Settings) (any, error) {
		digest, err := m.Test(r.Context(), s)
		return map[string]string{"digest": digest}, err
	}))
	mux.HandleFunc("POST /api/containers/pull", handle(func(r *http.Request, in imageRequest) (any, error) {
		digest, err := runner.EnsureImage(r.Context(), in.runtime(), in.Image)
		return map[string]string{"digest": digest}, err
	}))
	mux.HandleFunc("GET /api/containers/runtimes", handle(func(r *http.Request, _ none) (any, error) {
		return runner.Runtimes(r.Context()), nil
	}))
	mux.HandleFunc("POST /api/containers/runtimes/{runtime}/start", handle(func(r *http.Request, _ none) (any, error) {
		if err := runner.StartRuntime(r.Context(), r.PathValue("runtime")); err != nil {
			return nil, err
		}
		return runner.Runtimes(r.Context()), nil
	}))
	mux.HandleFunc("POST /api/containers/runtimes/{runtime}/install", handle(func(r *http.Request, _ none) (any, error) {
		if err := runner.InstallRuntime(r.Context(), r.PathValue("runtime")); err != nil {
			return nil, err
		}
		return runner.Runtimes(r.Context()), nil
	}))
	mux.HandleFunc("GET /api/containers/images", handle(func(r *http.Request, _ none) (any, error) {
		return runner.Images(r.Context(), r.URL.Query().Get("runtime"))
	}))
	mux.HandleFunc("POST /api/containers/images/pull", handle(func(r *http.Request, in imageRequest) (any, error) {
		digest, err := runner.PullImage(r.Context(), in.runtime(), in.Image)
		return map[string]string{"digest": digest}, err
	}))
	mux.HandleFunc("POST /api/containers/images/remove", handle(func(r *http.Request, in imageRequest) (any, error) {
		if m != nil {
			if s := m.Settings(); s.Enabled && s.Runtime == in.runtime() && s.Image == in.Image && m.Active() > 0 {
				return nil, httpError(http.StatusConflict, "finish or cancel active grading before removing its image")
			}
		}
		return none{}, runner.RemoveImage(r.Context(), in.runtime(), in.Image)
	}))
	mux.HandleFunc("PUT /api/containers/settings", handle(func(r *http.Request, in struct {
		Settings     runner.Settings `json:"settings"`
		CancelActive bool            `json:"cancelActive"`
	}) (any, error) {
		if in.Settings.Enabled && !canEnable() {
			return nil, httpError(http.StatusConflict, "connect a gradebook before enabling code execution")
		}
		if err := m.Configure(r.Context(), in.Settings, in.CancelActive); err != nil {
			return nil, err
		}
		return m.Diagnostics(r.Context())
	}))
	mux.HandleFunc("POST /api/containers/retry", handle(func(r *http.Request, _ none) (any, error) {
		if err := m.Reconcile(r.Context()); err != nil {
			return nil, err
		}
		return m.Diagnostics(r.Context())
	}))
	mux.HandleFunc("GET /api/containers/attempts/{id}/logs", handle(func(r *http.Request, _ none) (any, error) {
		after, err := logCursor(r)
		if err != nil {
			return nil, err
		}
		log, err := m.Logs(r.Context(), r.PathValue("id"), after)
		return log, logError(err)
	}))
	mux.HandleFunc("GET /api/containers/attempts/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		after, err := logCursor(r)
		if err != nil {
			respond(w, nil, err)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unavailable", http.StatusInternalServerError)
			return
		}
		initial := true
		for {
			// Subscribe before reading to close the snapshot/notification race.
			changed := m.LogChanges()
			log, err := m.Logs(r.Context(), r.PathValue("id"), after)
			if err != nil {
				if initial {
					respond(w, nil, logError(err))
				}
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Accel-Buffering", "no")
			final := log.Status != "running" && log.Status != "starting"
			if initial || len(log.Entries) > 0 || final {
				if _, err := fmt.Fprintf(w, "id: %d\n", log.Next); err != nil {
					return
				}
				if err := writeEvent(w, "log", log); err != nil {
					return
				}
				flusher.Flush()
				initial = false
				after = log.Next
			}
			if final {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-changed:
			case <-time.After(15 * time.Second):
				if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	})
	return guard(mux)
}

type imageRequest struct {
	Runtime string `json:"runtime"`
	Image   string `json:"image"`
}

func (in imageRequest) runtime() string {
	if in.Runtime == "" {
		return runner.RuntimeDocker
	}
	return in.Runtime
}

func logError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return httpError(http.StatusNotFound, "unknown grading attempt")
	}
	return err
}

func logCursor(r *http.Request) (int64, error) {
	value := r.Header.Get("Last-Event-ID")
	if value == "" {
		value = r.URL.Query().Get("after")
	}
	if value == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 {
		return 0, errors.New("invalid output sequence number")
	}
	return n, nil
}
