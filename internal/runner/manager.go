package runner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Manager coordinates grading containers and maintains their durable catalog.
// op serializes resource transitions, including creation and verification.
// Readers and admission checks use mu, so diagnostics stay responsive while a
// runtime operation or a crash-recovery checkpoint is in progress.
type Manager struct {
	op                  sync.Mutex
	mu                  sync.Mutex
	db                  *sql.DB
	lock                *os.File
	dir                 string
	workspace           string
	owner               string
	rt                  backend
	settings            Settings
	image               imageInfo
	admitting, closing  bool
	launchEnabled       bool
	lifetime            context.Context
	stop                context.CancelFunc
	phase, detail       string
	health              string
	lastHealth          time.Time
	active              map[string]*Handle
	changed, logChanged chan struct{}
	checkpoint          func(string) // crash tests stop the process after actual durable commits
}

// OpenManager opens the local runner catalog and prepares the Docker and
// Apple container backends.
func OpenManager(dir string) (*Manager, error) { return openManager(dir, runtimes{}) }

func openManager(dir string, rt backend) (*Manager, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	lock, err := installationLock(dir)
	if err != nil {
		return nil, err
	}
	lifetime, stop := context.WithCancel(context.Background())
	m := &Manager{lifetime: lifetime, stop: stop, dir: dir, rt: rt, lock: lock, phase: "reconciling", settings: Settings{Runtime: "docker", Image: initialImage(), Capacity: 3}, active: map[string]*Handle{}, changed: make(chan struct{}), logChanged: make(chan struct{})}
	if err := m.initialize(); err != nil {
		m.failure(err)
	}
	return m, nil
}

// Keep diagnostics and retry available even when the local log catalog cannot
// be opened. Only ownership of the installation is a prerequisite to serving.
func (m *Manager) initialize() error {
	db, err := openCatalog(m.dir)
	if err != nil {
		return fmt.Errorf("open sandbox ownership and log catalog: %w", err)
	}
	var owner string
	var settings Settings
	err = db.QueryRow("SELECT owner,enabled,runtime,image,capacity FROM installation WHERE id=1").Scan(&owner, &settings.Enabled, &settings.Runtime, &settings.Image, &settings.Capacity)
	if err == nil && !resourceID.MatchString(owner) {
		err = errors.New("invalid sandbox installation identity")
	}
	if err == nil {
		err = settings.validate()
	}
	workspace := filepath.Join(m.dir, "workspaces", owner)
	if err == nil {
		err = privateDir(workspace)
	}
	if err != nil {
		db.Close()
		return err
	}
	m.mu.Lock()
	if m.launchEnabled {
		settings.Enabled = true
	}
	m.workspace, m.owner, m.db, m.settings = workspace, owner, db, settings
	m.mu.Unlock()
	return nil
}

func (m *Manager) notifyLocked() { close(m.changed); m.changed = make(chan struct{}) }
func (m *Manager) state(phase, detail string, admit bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.phase, m.detail, m.admitting = phase, detail, admit && !m.closing
	m.notifyLocked()
}
func (m *Manager) failure(err error) error { m.state("blocked", err.Error(), false); return err }
func (m *Manager) signalLogs() {
	m.mu.Lock()
	defer m.mu.Unlock()
	close(m.logChanged)
	m.logChanged = make(chan struct{})
}

// LogChanges returns a channel that closes when retained output or attempt state changes.
func (m *Manager) LogChanges() <-chan struct{} { m.mu.Lock(); defer m.mu.Unlock(); return m.logChanged }

// Settings returns the active runner configuration.
func (m *Manager) Settings() Settings { m.mu.Lock(); defer m.mu.Unlock(); return m.settings }

// Active returns the number of grading attempts holding a container.
func (m *Manager) Active() int { m.mu.Lock(); defer m.mu.Unlock(); return len(m.active) }

// Admission reports whether the manager can accept grading work.
func (m *Manager) Admission() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.admitting {
		return nil
	}
	if m.detail != "" {
		return errors.New(m.detail)
	}
	return fmt.Errorf("sandbox admission is closed (%s)", m.phase)
}

// Diagnostics return the current recovery state immediately; a slow runtime
// check never holds the lifecycle lock or a container-log subscription.
func (m *Manager) runtimeHealthLocked() string {
	if m.phase == "blocked" {
		return "Check required"
	}
	if !m.settings.Enabled {
		return "Execution disabled"
	}
	if !m.admitting || m.image.endpoint == "" {
		return "Checking runtime"
	}
	if !m.closing && time.Since(m.lastHealth) > 10*time.Second {
		m.lastHealth = time.Now()
		endpoint := m.image.endpoint
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			_, err := m.rt.list(ctx, endpoint, m.owner)
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.image.endpoint != endpoint {
				return
			}
			m.health = "Available"
			if err != nil {
				m.health = "Unavailable"
			}
		}()
	}
	if m.health == "" {
		return "Checking runtime"
	}
	return m.health
}

// Test verifies the supplied runner settings without applying them.
func (m *Manager) Test(ctx context.Context, s Settings) (string, error) {
	if err := s.validate(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	image, err := m.rt.resolve(ctx, s.Runtime, s.Image)
	return image.digest, err
}

// Configure tests an enabled draft before touching the pool. On disable the
// choice is saved first, so a crash during draining cannot re-enable tools.
func (m *Manager) Configure(ctx context.Context, s Settings, cancelActive bool) error {
	if err := s.validate(); err != nil {
		return err
	}
	m.op.Lock()
	defer m.op.Unlock()
	if m.db == nil {
		return errors.New("retry sandbox recovery before changing settings")
	}
	ctx, stop := context.WithTimeout(ctx, 45*time.Second)
	defer stop()
	var image imageInfo
	var err error
	if s.Enabled {
		image, err = m.rt.resolve(ctx, s.Runtime, s.Image)
		if err != nil {
			return err
		}
	}
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return errors.New("the service is shutting down")
	}
	current := m.settings
	if len(m.active) > 0 && s.Enabled && (s != current || image.id != m.image.id || image.digest != m.image.digest) {
		m.mu.Unlock()
		return errors.New("finish or cancel active grading before changing the container configuration")
	}
	oldPhase, oldDetail, oldAdmit := m.phase, m.detail, m.admitting
	m.admitting = false
	m.notifyLocked()
	m.mu.Unlock()
	if _, err = m.db.ExecContext(ctx, "UPDATE installation SET enabled=?,runtime=?,image=?,capacity=? WHERE id=1", s.Enabled, s.Runtime, s.Image, s.Capacity); err != nil {
		m.state(oldPhase, oldDetail, oldAdmit)
		return err
	}
	m.mu.Lock()
	m.launchEnabled = false
	m.settings, m.image = s, image
	m.mu.Unlock()
	if !s.Enabled && cancelActive {
		for _, h := range m.handles() {
			if h.enabled {
				h.cancelJob()
			}
		}
	}
	if oldPhase == "reconciling" {
		m.state(oldPhase, oldDetail, false)
		return nil
	}
	if oldAdmit && current == s && s.Enabled && len(m.handles()) > 0 {
		m.state("ready", "", true)
		return nil
	}
	return m.reconcile(ctx)
}

// Reconcile checks for runner resources left by earlier processes and recovers their state.
func (m *Manager) Reconcile(ctx context.Context) error {
	return m.ReconcileLaunch(ctx, false)
}

// ReconcileLaunch treats --run-code as a process-local override. Admission
// stays closed through cleanup and warming, including retries after an image
// or runtime failure. A later launch without the flag uses the teacher's
// saved settings.
func (m *Manager) ReconcileLaunch(ctx context.Context, forceEnable bool) error {
	m.op.Lock()
	defer m.op.Unlock()
	m.mu.Lock()
	closing := m.closing
	if forceEnable && !m.settings.Enabled {
		m.launchEnabled = true
		m.settings.Enabled = true
		m.admitting = false
		m.notifyLocked()
	}
	alreadyReady := m.admitting
	m.mu.Unlock()
	if closing {
		return errors.New("the service is shutting down")
	}
	if alreadyReady {
		return nil
	}
	if m.db == nil {
		if err := m.initialize(); err != nil {
			return m.failure(err)
		}
	}
	return m.reconcile(ctx)
}

func (m *Manager) handles() []*Handle {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]*Handle, 0, len(m.active))
	for _, h := range m.active {
		result = append(result, h)
	}
	return result
}

func (m *Manager) reconcile(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	end := context.AfterFunc(m.lifetime, cancel)
	defer end()
	m.state("reconciling", "Inspecting app-owned containers and workspaces", false)
	// Each runtime call has a deadline, independent of UI/diagnostic requests.
	settings := m.Settings()
	if err := m.discover(ctx, settings); err != nil {
		return m.failure(err)
	}
	items, err := readResources(ctx, m.db)
	if err != nil {
		return m.failure(err)
	}
	active := map[string]bool{}
	for _, h := range m.handles() {
		active[h.ID] = true
	}
	for _, r := range items {
		if err := ctx.Err(); err != nil {
			return m.failure(err)
		}
		if active[r.AttemptID] {
			continue
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		err := m.dispose(cleanup, r, "interrupted", nil)
		cancel()
		if err != nil {
			return m.failure(err)
		}
	}
	// A process may die after reserving a disabled attempt or between its
	// initial attempt record and its resource intent. Neither creates a resource.
	rows, err := m.db.QueryContext(ctx, "SELECT id FROM attempts WHERE finished=0")
	if err != nil {
		return m.failure(err)
	}
	var abandoned []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return m.failure(err)
		}
		if !active[id] {
			abandoned = append(abandoned, id)
		}
	}
	err = errors.Join(rows.Err(), rows.Close())
	if err != nil {
		return m.failure(err)
	}
	for _, id := range abandoned {
		if err := m.setAttemptDone(ctx, id, "interrupted", nil); err != nil {
			return m.failure(err)
		}
	}
	if settings.Enabled && len(active) == 0 {
		m.state("warming", "Starting an unused grading container", false)
		pull, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		image, err := m.rt.resolve(pull, settings.Runtime, settings.Image)
		if err != nil {
			return m.failure(fmt.Errorf("inspect configured image: %w", err))
		}
		m.mu.Lock()
		m.image = image
		m.health, m.lastHealth = "Available", time.Now()
		m.mu.Unlock()
		if _, _, err := m.create(pull, "", image); err != nil {
			return m.failure(err)
		}
	}
	if !settings.Enabled {
		for _, h := range m.handles() {
			if h.enabled {
				m.state("draining", "Finishing active grading before disabling execution", false)
				return nil
			}
		}
	}
	m.state("ready", "", true)
	return nil
}

// Discover on the selected runtime and any endpoint with pending cleanup.
// The resource intent is committed before creating a container, so an unused
// runtime with no resource records cannot have an interrupted creation.
func (m *Manager) discover(ctx context.Context, settings Settings) error {
	rows, err := m.db.QueryContext(ctx, `
		SELECT endpoint, MAX(tracked) FROM (
			SELECT endpoint, 0 AS tracked FROM runtimes
			UNION ALL
			SELECT endpoint, 1 AS tracked FROM resources WHERE endpoint<>''
		) GROUP BY endpoint`)
	if err != nil {
		return err
	}
	var endpoints []string
	for rows.Next() {
		var ep string
		var tracked bool
		if err := rows.Scan(&ep, &tracked); err != nil {
			rows.Close()
			return err
		}
		if tracked || (settings.Enabled && runtimeOf(ep) == settings.Runtime) {
			endpoints = append(endpoints, ep)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, ep := range endpoints {
		probe, cancel := context.WithTimeout(ctx, 10*time.Second)
		owned, err := m.rt.list(probe, ep, m.owner)
		cancel()
		if err != nil {
			return fmt.Errorf("inspect required %s runtime %s: %w", runtimeOf(ep), ep, err)
		}
		for _, c := range owned {
			if !resourceID.MatchString(c.resource) {
				return errors.New("invalid resource identity on container runtime")
			}
			// A discovery on a different endpoint with the same ID is ambiguous.
			var stored string
			err := m.db.QueryRowContext(ctx, "SELECT endpoint FROM resources WHERE id=?", c.resource).Scan(&stored)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				_, err = m.db.ExecContext(ctx, "INSERT INTO resources(id,endpoint,image,digest,status) VALUES(?,?,'','','disposing')", c.resource, ep)
			case err == nil && stored != ep:
				err = errors.New("conflicting endpoints for an app-owned container")
			}
			if err != nil {
				return err
			}
		}
	}
	dirs, err := os.ReadDir(m.workspace)
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if !resourceID.MatchString(dir.Name()) {
			continue
		}
		_, err := m.db.ExecContext(ctx, "INSERT OR IGNORE INTO resources(id,endpoint,image,digest,status) VALUES(?,'','','','disposing')", dir.Name())
		if err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) owned(ctx context.Context, endpoint, rid string) ([]instance, error) {
	if endpoint == "" {
		return nil, nil
	}
	owned, err := m.rt.list(ctx, endpoint, m.owner)
	if err != nil {
		return nil, err
	}
	var out []instance
	for _, instance := range owned {
		if instance.resource == rid {
			out = append(out, instance)
		}
	}
	return out, nil
}

// Intent precedes both mkdir and Docker create. The immutable engine ID is
// selected during image resolution; no pull occurs when claiming a student job.
func (m *Manager) create(ctx context.Context, attempt string, image imageInfo) (rid, container string, err error) {
	rid = newID()
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO runtimes(endpoint) VALUES(?)", image.endpoint); err != nil {
		return "", "", err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO resources(id,attempt,endpoint,image,digest,status) VALUES(?,?,?,?,?,'creating')", rid, attempt, image.endpoint, m.Settings().Image, image.digest); err != nil {
		return "", "", err
	}
	if err = tx.Commit(); err != nil {
		return "", "", err
	}
	dir, err := makeWorkspace(m.workspace, rid)
	if err != nil {
		return rid, "", fmt.Errorf("create managed workspace: %w", err)
	}
	if err = m.rt.create(ctx, m.owner, rid, dir, "grader-"+m.owner[:12]+"-"+rid, image); err != nil {
		return rid, "", fmt.Errorf("create grading container: %w", err)
	}
	all, err := m.owned(ctx, image.endpoint, rid)
	if err != nil {
		return rid, "", err
	}
	if len(all) != 1 || !all[0].running {
		return rid, "", errors.New("could not verify that the new app-owned container is running")
	}
	status := "running"
	if attempt == "" {
		status = "ready"
	}
	_, err = m.db.ExecContext(ctx, "UPDATE resources SET status=? WHERE id=?", status, rid)
	return rid, all[0].id, err
}

func (m *Manager) point(step string) {
	if m.checkpoint != nil {
		m.checkpoint(step)
	}
}

func (m *Manager) dispose(ctx context.Context, r Resource, status string, code *int) error {
	if _, err := m.db.ExecContext(ctx, "UPDATE resources SET status='disposing' WHERE id=?", r.ID); err != nil {
		return err
	}
	owned, err := m.owned(ctx, r.endpoint, r.ID)
	if err != nil {
		return fmt.Errorf("inspect container before cleanup: %w", err)
	}
	if !r.captured {
		type sample struct{ stream, text string }
		var samples []sample
		for _, c := range owned {
			if err := m.rt.stop(ctx, r.endpoint, c.id); err != nil {
				remaining, checkErr := m.owned(ctx, r.endpoint, r.ID)
				if checkErr != nil || len(remaining) > 0 {
					return fmt.Errorf("quiesce grading container: %w", errors.Join(err, checkErr))
				}
				continue
			}
			stdout, stderr, err := m.rt.tail(ctx, r.endpoint, c.id)
			if err != nil {
				remaining, checkErr := m.owned(ctx, r.endpoint, r.ID)
				if checkErr != nil || len(remaining) > 0 {
					return fmt.Errorf("capture final runtime log: %w", errors.Join(err, checkErr))
				}
				continue
			}
			samples = append(samples, sample{"runtime-stdout", stdout}, sample{"runtime-stderr", stderr})
		}
		tx, err := m.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("persist final runtime log: %w", err)
		}
		defer tx.Rollback()
		for _, s := range samples {
			if r.AttemptID == "" && s.text != "" {
				// An abandoned unused or partially created resource can also have
				// runtime output. Keep it inspectable after disposal.
				r.AttemptID = r.ID
				if _, err := tx.ExecContext(ctx, "INSERT INTO attempts(id,homework,student,status,started) VALUES(?,'','','disposing',?)", r.ID, time.Now().UnixMilli()); err != nil {
					return err
				}
			}
			if err := appendOutput(ctx, tx, r.AttemptID, s.stream, s.text); err != nil {
				return fmt.Errorf("persist final runtime log: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE resources SET captured=1,attempt=? WHERE id=?", r.AttemptID, r.ID); err != nil {
			return fmt.Errorf("checkpoint final runtime log: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("persist final runtime log: %w", err)
		}
		m.signalLogs()
		m.point("tail-captured")
	}
	// Reinspect even after a removal checkpoint. Only immutable IDs obtained
	// from the installation and resource labels are ever sent to rm.
	for _, c := range owned {
		if err := m.rt.remove(ctx, r.endpoint, c.id); err != nil {
			remaining, checkErr := m.owned(ctx, r.endpoint, r.ID)
			if checkErr != nil || len(remaining) > 0 {
				return fmt.Errorf("remove grading container: %w", errors.Join(err, checkErr))
			}
		}
	}
	remaining, err := m.owned(ctx, r.endpoint, r.ID)
	if err != nil {
		return fmt.Errorf("verify container removal: %w", err)
	}
	if len(remaining) > 0 {
		return errors.New("grading container still exists after removal")
	}
	if !r.removed {
		if _, err := m.db.ExecContext(ctx, "UPDATE resources SET removed=1 WHERE id=?", r.ID); err != nil {
			return err
		}
		m.point("container-removed")
	}
	if err := removeWorkspace(m.workspace, r.ID); err != nil {
		return fmt.Errorf("remove managed workspace: %w", err)
	}
	if !r.cleaned {
		if _, err := m.db.ExecContext(ctx, "UPDATE resources SET cleaned=1 WHERE id=?", r.ID); err != nil {
			return err
		}
		m.point("workspace-removed")
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM resources WHERE id=? AND captured AND removed AND cleaned", r.ID); err != nil {
		return err
	}
	if r.AttemptID != "" {
		if _, err = tx.ExecContext(ctx, "UPDATE attempts SET status=?,finished=?,exit_code=? WHERE id=? AND finished=0", status, time.Now().UnixMilli(), code, r.AttemptID); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err == nil {
		m.signalLogs()
	}
	return err
}

// Close uses fresh contexts. Killing the process at any point leaves enough
// intent and checkpoints for the next owner to resume the same teardown.
func (m *Manager) Close() error {
	m.stop()
	m.mu.Lock()
	m.closing, m.admitting = true, false
	m.notifyLocked()
	m.mu.Unlock()
	for _, h := range m.handles() {
		h.cancelJob()
	}
	m.op.Lock()
	defer m.op.Unlock()
	if m.db == nil {
		return m.lock.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var result error
	for _, h := range m.handles() {
		if err := h.finishLocked(ctx, context.Canceled); err != nil {
			result = errors.Join(result, err)
		}
	}
	items, err := readResources(ctx, m.db)
	if err != nil {
		result = errors.Join(result, err)
	}
	for _, r := range items {
		if err = m.dispose(ctx, r, "interrupted", nil); err != nil {
			result = errors.Join(result, err)
		}
	}
	return errors.Join(result, m.db.Close(), m.lock.Close())
}
