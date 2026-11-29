package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The live test kills a separate process. Nothing in the release binary reads
// crash-injection flags or exposes test checkpoints over its API.
type liveFixture struct {
	Owner, Endpoint string
	Attempts        []string
	Containers      []string
	Resources       []string
}
type pausedRecovery struct {
	Phase                       string
	Admitting                   bool
	Ready, Started, GradeStatus int
	RetryAfter                  string
}

func waitFixture(path string, done <-chan error) error {
	deadline := time.NewTimer(45 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return nil
		}
		select {
		case err := <-done:
			return fmt.Errorf("fixture process exited early: %v", err)
		case <-deadline.C:
			return errors.New("timed out waiting for fixture " + path)
		case <-tick.C:
		}
	}
}

func runToCheckpoint(t *testing.T, dir, stage string) []byte {
	t.Helper()
	report := filepath.Join(dir, stage+".json")
	test := "TestSandboxCrashProcess"
	if stage != "seed" {
		test = "TestRecoveryHTTPProcess"
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+test+"$")
	cmd.Env = append(os.Environ(), "GRADER_FIXTURE_DIR="+dir, "GRADER_FIXTURE_STAGE="+stage)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	if err := waitFixture(report, done); err != nil {
		t.Fatalf("%v: %s", err, output.String())
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	<-done
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeFixture(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".writing", data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".writing", path); err != nil {
		t.Fatal(err)
	}
}

func TestSandboxCrashProcess(t *testing.T) {
	dir, stage := os.Getenv("GRADER_FIXTURE_DIR"), os.Getenv("GRADER_FIXTURE_STAGE")
	if dir == "" || stage != "seed" {
		t.Skip("subprocess of the Docker crash test")
	}
	m, err := OpenManager(filepath.Join(dir, "installation"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := t.Context()

	if err := m.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	s := m.Settings()
	s.Enabled = true
	s.Capacity = 2
	if err := m.Configure(ctx, s, false); err != nil {
		t.Fatal(err)
	}
	report := liveFixture{Owner: m.owner, Endpoint: m.image.endpoint}
	for i := range 2 {
		h, wait := m.Reserve(ctx, func() {}, "Sandbox fixture", fmt.Sprintf("Student %d", i))
		if wait != nil {
			t.Fatal("unexpected capacity wait")
		}
		if err := h.Start(ctx); err != nil {
			t.Fatal(err)
		}
		marker := "streamed-" + h.ID
		_, err = h.Exec(ctx, []string{"sh", "-c", `touch marker; mkdir locked; touch locked/file; chmod 000 locked; ln -s "$2" symlink; printf '%s\n' "$1"; printf 'live-stderr\n' >&2`, "test", marker, filepath.Join(dir, "outside")}, nil)
		if err != nil {
			t.Fatal(err)
		}
		report.Attempts = append(report.Attempts, h.ID)
		report.Containers = append(report.Containers, h.container)
		report.Resources = append(report.Resources, h.resource)
	}
	if h, wait := m.Reserve(ctx, func() {}, "overflow", "student"); h != nil || wait == nil {
		t.Fatal("live capacity exceeded")
	}
	writeFixture(t, filepath.Join(dir, "seed.json"), report)
	select {}

}

func TestDockerCrashRecovery(t *testing.T) {
	if os.Getenv("GRADER_TEST_DOCKER") != "1" {
		t.Skip("set GRADER_TEST_DOCKER=1 to run live crash recovery")
	}
	for _, disabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("disabled=%t", disabled), func(t *testing.T) {
			ctx := t.Context()
			// A short socket alias lets us remove and restore only this fixture's
			// access to the runtime while the real Docker daemon stays healthy.
			dir, err := os.MkdirTemp("/tmp", "grader-live-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
			image, err := (docker{}).resolve(ctx, DefaultImage)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(dir, "outside"), 0700); err != nil {
				t.Fatal(err)
			}
			socket := filepath.Join(dir, "engine.sock")
			if err := os.Symlink(strings.TrimPrefix(image.endpoint, "unix://"), socket); err != nil {
				t.Fatal(err)
			}
			t.Setenv("DOCKER_HOST", "unix://"+socket)
			t.Setenv("DOCKER_CONTEXT", "")
			if disabled {
				t.Setenv("GRADER_FIXTURE_DISABLED", "yes")
			}
			install := filepath.Join(dir, "installation")
			t.Cleanup(func() {
				if _, err := os.Lstat(socket); err != nil {
					_ = os.Rename(socket+".off", socket)
				}
				m, err := OpenManager(install)
				if err == nil {
					s := m.Settings()
					s.Enabled = false
					_ = m.Configure(context.Background(), s, false)
					_ = m.Reconcile(context.Background())
					_ = m.Close()
				}
			})
			var fixture liveFixture
			if err := json.Unmarshal(runToCheckpoint(t, dir, "seed"), &fixture); err != nil {
				t.Fatal(err)
			}
			for i, id := range fixture.Containers {
				_, err := dockerOutput(ctx, fixture.Endpoint, "exec", id, "sh", "-c", `printf '%s\n' "$1" > /proc/1/fd/1; printf '%s\n' "$2" > /proc/1/fd/2`, "test", "after-death-"+fixture.Attempts[i], "tail-stderr-"+fixture.Attempts[i])
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, stage := range []string{"tail-captured", "container-removed"} {
				var pause pausedRecovery
				if err := json.Unmarshal(runToCheckpoint(t, dir, stage), &pause); err != nil {
					t.Fatal(err)
				}
				if pause.Admitting || pause.Started != 0 || pause.Ready != 0 || pause.Phase != "reconciling" || pause.GradeStatus != 503 || pause.RetryAfter == "" {
					t.Fatalf("checkpoint %s: %+v", stage, pause)
				}
			}
			if err := os.Rename(socket, socket+".off"); err != nil {
				t.Fatal(err)
			}
			m, err := OpenManager(install)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.Reconcile(ctx); err == nil || m.Admission() == nil {
				t.Fatal("missing required runtime did not block admission")
			}
			if err := os.Rename(socket+".off", socket); err != nil {
				t.Fatal(err)
			}
			if err := m.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
			verify := func(m *Manager) {
				for _, id := range fixture.Attempts {
					log, err := m.Logs(ctx, id, 0)
					if err != nil {
						t.Fatal(err)
					}
					var text strings.Builder
					for _, e := range log.Entries {
						text.WriteString(e.Text)
					}
					for _, sentinel := range []string{"streamed-" + id, "after-death-" + id, "tail-stderr-" + id} {
						if strings.Count(text.String(), sentinel) != 1 {
							t.Fatalf("retained copies of %s: %d", sentinel, strings.Count(text.String(), sentinel))
						}
					}
					if log.Status != "interrupted" {
						t.Fatalf("unexpected final status: %s", log.Status)
					}
				}
			}
			verify(m)
			for _, rid := range fixture.Resources {
				owned, err := m.owned(ctx, fixture.Endpoint, rid)
				if err != nil || len(owned) != 0 {
					t.Fatalf("orphan container %s: %v", rid, err)
				}
				if _, err := os.Lstat(filepath.Join(m.workspace, rid)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("orphan workspace %s", rid)
				}
			}
			d, err := m.Diagnostics(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if disabled && len(d.Resources) != 0 || !disabled && (len(d.Resources) != 1 || d.Resources[0].Status != "ready") {
				t.Fatalf("unexpected pool after reconciliation: %+v", d.Resources)
			}
			if !disabled {
				h, _ := m.Reserve(ctx, func() {}, "Next", "Student")
				if err := h.Start(ctx); err != nil {
					t.Fatal(err)
				}
				if _, err := h.Exec(ctx, []string{"sh", "-c", "test ! -e marker && test ! -e locked"}, nil); err != nil {
					t.Fatal("next attempt was not clean", err)
				}
				if err := h.Finish(nil); err != nil {
					t.Fatal(err)
				}
			}
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			m, err = OpenManager(install)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err := m.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
			verify(m)
		})
	}
}
