package runner

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type memoryRuntime struct {
	mu            sync.Mutex
	live          map[string]instance
	created, peak int
}

func (f *memoryRuntime) resolve(context.Context, string, string) (imageInfo, error) {
	return imageInfo{"unix:///fixture", "image-id", "sha256:fixture"}, nil
}
func (f *memoryRuntime) list(context.Context, string, string) ([]instance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []instance
	for _, c := range f.live {
		result = append(result, c)
	}
	return result, nil
}
func (f *memoryRuntime) create(_ context.Context, _ string, id string, _, _ string, _ imageInfo) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.live == nil {
		f.live = map[string]instance{}
	}
	f.live[id] = instance{id: id, resource: id, running: true}
	f.created++
	f.peak = max(f.peak, len(f.live))
	return nil
}
func (f *memoryRuntime) stop(context.Context, string, string) error { return nil }
func (f *memoryRuntime) tail(_ context.Context, _, id string) (string, string, error) {
	return "runtime-" + id, "", nil
}
func (f *memoryRuntime) remove(_ context.Context, _, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.live, id)
	return nil
}
func (f *memoryRuntime) exec(context.Context, string, string, []string, io.Reader, io.Writer, io.Writer) error {
	return nil
}

type runtimeWithOfflineEndpoint struct {
	memoryRuntime
	selected, offline string
}

func (f *runtimeWithOfflineEndpoint) resolve(context.Context, string, string) (imageInfo, error) {
	return imageInfo{f.selected, "image-id", "sha256:fixture"}, nil
}

func (f *runtimeWithOfflineEndpoint) list(ctx context.Context, endpoint, owner string) ([]instance, error) {
	if endpoint == f.offline {
		return nil, errors.New("runtime is offline")
	}
	if endpoint != f.selected {
		return nil, nil
	}
	return f.memoryRuntime.list(ctx, endpoint, owner)
}

func TestRecoveryOnlyRequiresInactiveRuntimeWithTrackedResources(t *testing.T) {
	for _, tc := range []struct{ runtime, selected, offline string }{
		{RuntimeContainer, appleEndpoint, "unix:///fixture"},
		{RuntimeDocker, "unix:///fixture", appleEndpoint},
	} {
		t.Run(tc.runtime, func(t *testing.T) {
			if tc.runtime == RuntimeContainer && !appleSupported() {
				t.Skip("Apple container settings require an Apple silicon Mac")
			}
			ctx := t.Context()
			rt := &runtimeWithOfflineEndpoint{selected: tc.selected, offline: tc.offline}
			m, err := openManager(t.TempDir(), rt)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err := m.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := m.db.Exec("INSERT INTO runtimes(endpoint) VALUES(?)", tc.offline); err != nil {
				t.Fatal(err)
			}
			s := m.Settings()
			s.Runtime, s.Enabled = tc.runtime, true
			if err := m.Configure(ctx, s, false); err != nil {
				t.Fatal(err)
			}
			h, _ := m.Reserve(ctx, func() {}, "homework", "student")
			if h == nil || h.image.endpoint != tc.selected {
				t.Fatal("grading did not reserve the selected runtime")
			}
			if err := h.Start(ctx); err != nil {
				t.Fatal(err)
			}
			if err := h.Finish(nil); err != nil {
				t.Fatal(err)
			}
			if _, err := m.db.Exec(`INSERT INTO resources(id,endpoint,image,digest,status) VALUES(?,?,?,?,'creating')`, newID(), tc.offline, s.Image, "sha256:fixture"); err != nil {
				t.Fatal(err)
			}
			if err := m.Configure(ctx, s, false); err == nil || !strings.Contains(err.Error(), "runtime is offline") {
				t.Fatalf("expected offline runtime to block pending cleanup, got %v", err)
			}
			if m.Admission() == nil {
				t.Fatal("grading opened while cleanup was pending")
			}
			rt.offline = ""
			if err := m.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCatalogFailureAllowsDiagnosticsAndRetry(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "catalog.sqlite")
	if err := os.Mkdir(bad, 0700); err != nil {
		t.Fatal(err)
	}
	m, err := openManager(dir, &memoryRuntime{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	d, err := m.Diagnostics(t.Context())
	if err != nil || d.Admitting || d.Phase != "blocked" {
		t.Fatalf("diagnostics: %+v %v", d, err)
	}
	if _, err := openManager(dir, &memoryRuntime{}); err == nil {
		t.Fatal("second service acquired owner lock")
	}
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	if err := m.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := m.Admission(); err != nil {
		t.Fatal(err)
	}
}

func TestDisposalFailurePreservesContainerUntilFinalTailIsDurable(t *testing.T) {
	ctx := t.Context()
	f := &memoryRuntime{}
	m, err := openManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	s := m.Settings()
	s.Enabled = true
	s.Capacity = 1
	if err := m.Configure(ctx, s, false); err != nil {
		t.Fatal(err)
	}
	h, _ := m.Reserve(ctx, func() {}, "hw", "student")
	if err := h.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(`CREATE TRIGGER unavailable BEFORE INSERT ON output WHEN NEW.stream='runtime-stdout' BEGIN SELECT RAISE(ABORT,'fixture full disk'); END`); err != nil {
		t.Fatal(err)
	}
	if err := h.Finish(nil); err == nil {
		t.Fatal("acknowledged a failed tail save")
	}
	d, err := m.Diagnostics(ctx)
	if err != nil || d.Admitting || !strings.Contains(d.Detail, "persist final runtime log") || len(d.Resources) != 1 || len(f.live) != 1 {
		t.Fatalf("failed checkpoint: %+v %v", d, err)
	}
	if _, err := os.Stat(filepath.Join(m.workspace, h.resource)); err != nil {
		t.Fatal("workspace lost before tail save", err)
	}
	if h.Alive() == nil {
		t.Fatal("expired handle remained callable")
	}
	if _, err := m.db.Exec("DROP TRIGGER unavailable"); err != nil {
		t.Fatal(err)
	}
	if err := m.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	out, err := m.Logs(ctx, h.ID, 0)
	if err != nil || len(out.Entries) != 1 || out.Entries[0].Text != "runtime-"+h.resource {
		t.Fatalf("retry output: %+v %v", out, err)
	}
	if _, ok := f.live[h.resource]; ok {
		t.Fatal("container survived retry")
	}
}

func TestConcurrentClaimsAndDisableChoice(t *testing.T) {
	ctx := t.Context()
	f := &memoryRuntime{}
	m, err := openManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	s := m.Settings()
	s.Enabled = true
	s.Capacity = 2
	if err := m.Configure(ctx, s, false); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	accepted := make(chan *Handle, 12)
	waiters := make(chan (<-chan struct{}), 12)
	var canceled atomic.Int32
	for range 12 {
		workers.Go(func() {
			h, wait := m.Reserve(ctx, func() { canceled.Add(1) }, "hw", "student")
			if wait != nil {
				waiters <- wait
				return
			}
			if err := h.Start(ctx); err != nil {
				t.Errorf("start: %v", err)
			}
			accepted <- h
		})
	}
	workers.Wait()
	if len(accepted) != 2 || len(waiters) != 10 || f.peak != 2 || f.created != 2 {
		t.Fatalf("claims %d, waits %d, peak %d, created %d", len(accepted), len(waiters), f.peak, f.created)
	}
	first, second := <-accepted, <-accepted
	if first.resource == second.resource {
		t.Fatal("ready container was shared")
	}
	s.Enabled = false
	if err := m.Configure(ctx, s, false); err != nil {
		t.Fatal(err)
	}
	if canceled.Load() != 0 || m.Admission() == nil || first.Alive() != nil {
		t.Fatal("finish choice canceled active grading or admitted new work")
	}
	if err := first.Finish(nil); err != nil {
		t.Fatal(err)
	}
	if m.Admission() == nil {
		t.Fatal("reopened before draining last attempt")
	}
	if err := m.Configure(ctx, s, true); err != nil {
		t.Fatal(err)
	}
	if canceled.Load() != 1 {
		t.Fatal("cancel choice did not target remaining active job")
	}
	if err := second.Finish(context.Canceled); err != nil {
		t.Fatal(err)
	}
	d, err := m.Diagnostics(ctx)
	if err != nil || !d.Admitting || d.Settings.Enabled || len(d.Resources) != 0 {
		t.Fatalf("after disable: %+v %v", d, err)
	}
}

func TestWorkspaceRemovalNeverFollowsStudentSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep")
	if err := os.WriteFile(keep, []byte("retained"), 0400); err != nil {
		t.Fatal(err)
	}
	id := newID()
	path, err := makeWorkspace(root, id)
	if err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(path, "locked")
	if err := os.Mkdir(locked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(locked, "outside")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0000); err != nil {
		t.Fatal(err)
	}
	if err := removeWorkspace(root, id); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	if err := removeWorkspace(root, id); err != nil {
		t.Fatal(err)
	}
	if err := removeWorkspace(root, "../escape"); err == nil {
		t.Fatal("invalid resource path accepted")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(keep)
	if err != nil || string(data) != "retained" {
		t.Fatalf("symlink target was modified: %v", err)
	}
}

type changingImage struct {
	memoryRuntime
	available bool
}

func (f *changingImage) resolve(ctx context.Context, runtime, image string) (imageInfo, error) {
	if !f.available {
		return imageInfo{}, errors.New("image unavailable")
	}
	return f.memoryRuntime.resolve(ctx, runtime, image)
}

func TestLaunchOverrideFailsClosedAndRetriesWithoutChangingSavedSettings(t *testing.T) {
	dir := t.TempDir()
	rt := &changingImage{}
	m, err := openManager(dir, rt)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := m.ReconcileLaunch(ctx, true); err == nil {
		t.Fatal("missing launch image accepted")
	}
	d, err := m.Diagnostics(ctx)
	if err != nil || d.Phase != "blocked" || d.Admitting || !strings.Contains(d.Detail, "image unavailable") {
		t.Fatalf("missing startup failure: %+v %v", d, err)
	}
	if h, _ := m.Reserve(ctx, func() {}, "test", "test"); h != nil {
		t.Fatal("job admitted without CLI-requested sandbox")
	}
	rt.available = true
	if err := m.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	d, err = m.Diagnostics(ctx)
	if err != nil || !d.Admitting || len(d.Resources) != 1 || d.Resources[0].Status != "ready" {
		t.Fatalf("retry: %+v %v", d, err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := openManager(dir, rt)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if err := next.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if next.Settings().Enabled {
		t.Fatal("CLI override replaced saved setting")
	}
}
