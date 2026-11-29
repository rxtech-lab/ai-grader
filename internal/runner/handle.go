package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Handle is issued only by Reserve. Tools close over it; an attempt ID supplied
// by a student or model is never sufficient to obtain execution privileges.
type Handle struct {
	ID                  string
	m                   *Manager
	ctx                 context.Context
	stop                context.CancelFunc
	cancelJob           context.CancelFunc
	homework, student   string
	enabled             bool
	image               imageInfo
	resource, container string
	// Finish cancels the handle first, then waits for accepted tool calls to
	// flush before capturing the final runtime log.
	work     sync.RWMutex
	finished bool // under Manager.op
}

// Enabled reports whether this grading attempt can use containers.
func (h *Handle) Enabled() bool { return h != nil && h.enabled }

// Alive checks whether the attempt can still run commands.
func (h *Handle) Alive() error {
	if h == nil || !h.enabled {
		return errors.New("this attempt has no execution sandbox")
	}
	if err := h.ctx.Err(); err != nil {
		return fmt.Errorf("grading attempt expired: %w", err)
	}
	return nil
}

// Context returns a context tied to both the parent request and the attempt lifetime.
func (h *Handle) Context(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	detach := context.AfterFunc(h.ctx, cancel)
	if h.ctx.Err() != nil {
		cancel()
	}
	return ctx, func() { detach(); cancel() }
}

// Reserve never waits for Docker. A failed capacity check leaves the student's
// job in its session queue; the returned channel wakes every waiting session
// after a slot is actually released or recovery completes.
func (m *Manager) Reserve(ctx context.Context, cancelJob context.CancelFunc, homework, student string) (*Handle, <-chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.admitting || m.closing {
		return nil, m.changed
	}
	if m.settings.Enabled && len(m.active) >= m.settings.Capacity {
		return nil, m.changed
	}
	life, stop := context.WithTimeout(ctx, 20*time.Minute)
	h := &Handle{ID: newID(), m: m, ctx: life, stop: stop, cancelJob: cancelJob, enabled: m.settings.Enabled, image: m.image, homework: homework, student: student}
	m.active[h.ID] = h
	return h, nil
}

// Start starts the grading container for this attempt.
func (h *Handle) Start(ctx context.Context) (err error) {
	m := h.m
	m.op.Lock()
	defer m.op.Unlock()
	if h.finished {
		return errors.New("grading attempt has already finished")
	}
	if err := h.ctx.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	defer func() {
		if err != nil && ctx.Err() == nil {
			m.failure(err)
		}
	}()
	if _, err := m.db.ExecContext(ctx, "INSERT INTO attempts(id,homework,student,status,started) VALUES(?,?,?,'running',?)", h.ID, h.homework, h.student, time.Now().UnixMilli()); err != nil {
		return fmt.Errorf("record grading attempt: %w", err)
	}
	if !h.enabled {
		return nil
	}
	items, err := readResources(ctx, m.db)
	if err != nil {
		return err
	}
	occupied := len(items)
	for _, r := range items {
		if r.Status != "ready" || r.AttemptID != "" || r.Digest != h.image.digest || r.endpoint != h.image.endpoint {
			continue
		}
		owned, err := m.owned(ctx, r.endpoint, r.ID)
		if err != nil {
			return err
		}
		if len(owned) != 1 || !owned[0].running {
			cleanup, done := context.WithTimeout(context.Background(), 40*time.Second)
			err := m.dispose(cleanup, r, "interrupted", nil)
			done()
			if err != nil {
				return err
			}
			occupied--
			continue
		}
		updated, err := m.db.ExecContext(ctx, "UPDATE resources SET attempt=?,status='running' WHERE id=? AND status='ready' AND attempt=''", h.ID, r.ID)
		if err != nil {
			return err
		}
		n, err := updated.RowsAffected()
		if err != nil || n != 1 {
			return errors.New("could not claim the unused grading container")
		}
		h.resource, h.container = r.ID, owned[0].id
		return nil
	}
	if occupied >= m.Settings().Capacity {
		return errors.New("container capacity includes an unclaimed resource; retry recovery")
	}
	h.resource, h.container, err = m.create(ctx, h.ID, h.image)
	if err != nil {
		return err
	}
	return nil
}

type commandLog struct {
	mu        sync.Mutex
	handle    *Handle
	remaining int
	result    strings.Builder
	tail      tailBuffer
	stop      context.CancelFunc
	err       error
}
type commandStream struct {
	log    *commandLog
	stream string
}

func (w commandStream) Write(p []byte) (int, error) {
	l := w.log
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return 0, l.err
	}
	n := min(len(p), l.remaining)
	l.remaining -= n
	if n > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		l.err = l.handle.m.record(ctx, l.handle.ID, w.stream, string(p[:n]))
		cancel()
		if l.err != nil {
			l.stop()
			return 0, l.handle.m.failure(fmt.Errorf("persist execution output: %w", l.err))
		}
		if keep := min(n, (16<<10)-l.result.Len()); keep > 0 {
			l.result.Write(p[:keep])
		}
	}
	if n < len(p) {
		// Stop accepting further unbounded output. Terminate the entire attempt
		// before another command can run alongside a detached Docker exec.
		l.tail.Write(p[n:])
		l.err = errors.New("grading command exceeded its 256 KiB output limit")
		l.handle.stop()
		l.stop()
	}
	return len(p), nil
}

// Exec runs a command in the attempt's container and returns its output.
func (h *Handle) Exec(parent context.Context, argv []string, input io.Reader) (string, error) {
	h.work.RLock()
	defer h.work.RUnlock()
	if err := h.Alive(); err != nil {
		return "", err
	}
	if h.container == "" || len(argv) == 0 {
		return "", errors.New("the attempt workspace is not ready")
	}
	ctx, detach := h.Context(parent)
	defer detach()
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	l := &commandLog{handle: h, remaining: 256 << 10, tail: tailBuffer{limit: 2048}, stop: cancel}
	err := h.m.rt.exec(ctx, h.image.endpoint, h.container, argv, input, commandStream{l, "stdout"}, commandStream{l, "stderr"})
	if l.err != nil {
		err = l.err
	}
	if parent.Err() != nil {
		err = parent.Err()
	}
	code := 0
	if err != nil {
		code = -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
	}
	// The verifier may return a normal non-zero exit. Keep it in the durable
	// log alongside the output and return it to the tool invocation.
	line := fmt.Sprintf("Command exited with status %d\n", code)
	if l.remaining == 0 && l.err != nil {
		line = "[Output truncated at 256 KiB]\n" + l.tail.String() + "\n" + line
	}
	save, done := context.WithTimeout(context.Background(), 4*time.Second)
	recordErr := h.m.record(save, h.ID, "status", line)
	done()
	if recordErr != nil {
		return l.result.String(), h.m.failure(fmt.Errorf("persist command status: %w", recordErr))
	}
	result := l.result.String()
	if l.remaining < (256<<10)-(16<<10) {
		result += "\n(output truncated; see Container log)"
	}
	return result, err
}

// Finish finalizes the grading attempt and cleans up its resources.
func (h *Handle) Finish(outcome error) error {
	h.stop()
	m := h.m
	m.op.Lock()
	defer m.op.Unlock()
	cleanup, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	return h.finishLocked(cleanup, outcome)
}
func (h *Handle) finishLocked(ctx context.Context, outcome error) error {
	if h.finished {
		return nil
	}
	m := h.m
	h.stop()
	h.work.Lock()
	defer h.work.Unlock()
	h.finished = true
	status, code := "completed", 0
	if outcome != nil {
		status, code = "failed", 1
	}
	if errors.Is(outcome, context.Canceled) {
		status, code = "canceled", 130
	}
	if errors.Is(outcome, context.DeadlineExceeded) || errors.Is(h.ctx.Err(), context.DeadlineExceeded) {
		status, code = "timed out", 124
	}
	items, err := readResources(ctx, m.db)
	if err == nil {
		for _, r := range items {
			if r.AttemptID != h.ID {
				continue
			}
			err = m.dispose(ctx, r, status, &code)
			if err != nil {
				break
			}
		}
	}
	if err == nil {
		err = m.setAttemptDone(ctx, h.ID, status, &code)
	}
	if err != nil {
		m.failure(err)
	}
	m.mu.Lock()
	delete(m.active, h.ID)
	drained := m.phase == "draining"
	for _, active := range m.active {
		if active.enabled {
			drained = false
		}
	}
	if drained && !m.closing {
		m.phase, m.detail, m.admitting = "ready", "", true
	}
	m.notifyLocked()
	m.mu.Unlock()
	return err
}
