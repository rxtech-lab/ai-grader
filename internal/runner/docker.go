package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const ownerLabel = "org.rxlab.grader.installation"
const resourceLabel = "org.rxlab.grader.resource"

// imageInfo identifies a resolved image. id is what create receives: the
// immutable engine ID for Docker, or the local reference for Apple container.
type imageInfo struct{ endpoint, id, digest string }
type instance struct {
	id, resource string
	running      bool
}

// backend dispatches container operations. resolve selects a runtime by name;
// every other call carries the endpoint recorded with the resource.
type backend interface {
	resolve(context.Context, string, string) (imageInfo, error)
	list(context.Context, string, string) ([]instance, error)
	create(context.Context, string, string, string, string, imageInfo) error
	stop(context.Context, string, string) error
	tail(context.Context, string, string) (string, string, error)
	remove(context.Context, string, string) error
	exec(context.Context, string, string, []string, io.Reader, io.Writer, io.Writer) error
}

type docker struct{}

type tailBuffer struct {
	data      []byte
	limit     int
	truncated bool
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if n >= b.limit {
		b.truncated = b.truncated || len(b.data) > 0 || n > b.limit
		b.data = append(b.data[:0], p[n-b.limit:]...)
		return n, nil
	}
	if excess := len(b.data) + n - b.limit; excess > 0 {
		copy(b.data, b.data[excess:])
		b.data = b.data[:len(b.data)-excess]
		b.truncated = true
	}
	b.data = append(b.data, p...)
	return n, nil
}
func (b *tailBuffer) String() string {
	if b.truncated {
		return "[earlier output truncated]\n" + string(b.data)
	}
	return string(b.data)
}

func dockerCommand(ctx context.Context, endpoint string, args ...string) (*exec.Cmd, error) {
	if endpoint != "" {
		u, err := url.Parse(endpoint)
		if err != nil || u.Scheme != "unix" || u.Host != "" || !strings.HasPrefix(u.Path, "/") || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("Docker must use a local Unix socket")
		}
		args = append([]string{"--host", endpoint}, args...)
	}
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.WaitDelay = 2 * time.Second
	return cmd, nil
}

func dockerOutput(ctx context.Context, endpoint string, args ...string) (string, error) {
	cmd, err := dockerCommand(ctx, endpoint, args...)
	if err != nil {
		return "", err
	}
	out, diag := tailBuffer{limit: 256 << 10}, tailBuffer{limit: 2048}
	cmd.Stdout, cmd.Stderr = &out, &diag
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("Docker %s: %w %s", args[0], err, strings.TrimSpace(diag.String()))
	}
	if out.truncated {
		return "", errors.New("Docker response exceeded its size limit")
	}
	return strings.TrimSpace(string(out.data)), nil
}

var dockerID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func dockerEndpoint(ctx context.Context) (string, error) {
	// A persisted endpoint survives Docker Desktop context changes. Never bind
	// host workspace paths or send submissions to a remote daemon.
	endpoint := os.Getenv("DOCKER_HOST")
	if endpoint == "" || os.Getenv("DOCKER_CONTEXT") != "" {
		var err error
		endpoint, err = dockerOutput(ctx, "", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
		if err != nil {
			return "", err
		}
	}
	if endpoint == "" {
		return "", errors.New("Docker must use a local Unix socket")
	}
	return endpoint, nil
}

func (docker) resolve(ctx context.Context, image string) (imageInfo, error) {
	endpoint, err := dockerEndpoint(ctx)
	if err != nil {
		return imageInfo{}, err
	}
	return inspectImage(ctx, endpoint, image)
}

func inspectImage(ctx context.Context, endpoint, image string) (imageInfo, error) {
	raw, err := dockerOutput(ctx, endpoint, "image", "inspect", "--format", `{"id":{{json .Id}},"digests":{{json .RepoDigests}}}`, image)
	if err != nil {
		return imageInfo{}, err
	}
	var meta struct {
		ID      string
		Digests []string
	}
	if err := json.Unmarshal([]byte(raw), &meta); err != nil || !strings.HasPrefix(meta.ID, "sha256:") || !dockerID.MatchString(strings.TrimPrefix(meta.ID, "sha256:")) {
		return imageInfo{}, errors.New("Docker returned an invalid image ID")
	}
	result := imageInfo{endpoint: endpoint, id: meta.ID, digest: meta.ID}
	for _, ref := range meta.Digests {
		if _, digest, ok := strings.Cut(ref, "@sha256:"); ok && dockerID.MatchString(digest) {
			result.digest = "sha256:" + digest
			break
		}
	}
	return result, nil
}

func (docker) list(ctx context.Context, endpoint, owner string) ([]instance, error) {
	raw, err := dockerOutput(ctx, endpoint, "ps", "--all", "--no-trunc", "--filter", "label="+ownerLabel+"="+owner, "--format", `{{.ID}} {{.Label "`+resourceLabel+`"}} {{.State}}`)
	if err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(strings.NewReader(raw))
	out := []instance{}
	for sc.Scan() {
		parts := strings.Fields(sc.Text())
		if len(parts) != 3 || !dockerID.MatchString(parts[0]) || !resourceID.MatchString(parts[1]) {
			return nil, errors.New("invalid app-owned container label")
		}
		out = append(out, instance{id: parts[0], resource: parts[1], running: parts[2] == "running"})
	}
	return out, sc.Err()
}

func workspaceUser() (uid, gid int) {
	uid, gid = os.Getuid(), os.Getgid()
	if uid <= 0 {
		uid, gid = 65534, 65534
	}
	return
}

func (docker) create(ctx context.Context, owner, rid, path, name string, image imageInfo) error {
	uid, gid := workspaceUser()
	var mount bytes.Buffer
	w := csv.NewWriter(&mount)
	if err := w.Write([]string{"type=bind", "src=" + path, "dst=/workspace", "bind-propagation=rprivate"}); err != nil {
		return err
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	// Explicit entrypoint, immutable image, limits and offline network apply
	// equally to idle and claimed containers.
	id, err := dockerOutput(ctx, image.endpoint, "create", "--pull=never", "--name", name, "--label", ownerLabel+"="+owner, "--label", resourceLabel+"="+rid,
		"--restart=no", "--init", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--user", strconv.Itoa(uid)+":"+strconv.Itoa(gid), "--pids-limit=96", "--memory=768m", "--memory-swap=768m", "--cpus=1",
		"--tmpfs=/tmp:rw,exec,nosuid,nodev,size=256m,mode=1777", "--env", "HOME=/tmp", "--env", "GOCACHE=/tmp/go-cache", "--env", "GOMAXPROCS=2",
		"--mount", strings.TrimSpace(mount.String()), "--workdir=/workspace", "--no-healthcheck", "--log-driver=local", "--log-opt=max-size=1m", "--log-opt=max-file=2",
		"--entrypoint=/bin/sleep", image.id, "infinity")
	if err != nil {
		return err
	}
	if !dockerID.MatchString(id) {
		return errors.New("Docker returned an invalid container ID")
	}
	_, err = dockerOutput(ctx, image.endpoint, "start", id)
	return err
}
func (docker) stop(ctx context.Context, endpoint, id string) error {
	_, err := dockerOutput(ctx, endpoint, "stop", "--time=1", id)
	if err != nil {
		return err
	}
	state, err := dockerOutput(ctx, endpoint, "inspect", "--format", "{{.State.Running}}", id)
	if err != nil {
		return err
	}
	if state != "false" {
		return errors.New("container is still running")
	}
	return nil
}
func (docker) tail(ctx context.Context, endpoint, id string) (string, string, error) {
	cmd, err := dockerCommand(ctx, endpoint, "logs", "--tail=200", id)
	if err != nil {
		return "", "", err
	}
	out, diag := tailBuffer{limit: 32 << 10}, tailBuffer{limit: 32 << 10}
	cmd.Stdout, cmd.Stderr = &out, &diag
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("read Docker logs: %w", err)
	}
	return out.String(), diag.String(), nil
}
func (docker) remove(ctx context.Context, endpoint, id string) error {
	_, err := dockerOutput(ctx, endpoint, "rm", "--force", "--volumes", id)
	return err
}
func (docker) exec(ctx context.Context, endpoint, id string, argv []string, input io.Reader, stdout, stderr io.Writer) error {
	args := []string{"exec", "--interactive", "--workdir=/workspace", id, "/usr/bin/timeout", "--kill-after=2s", "--", "45s"}
	cmd, err := dockerCommand(ctx, endpoint, append(args, argv...)...)
	if err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = input, stdout, stderr
	return cmd.Run()
}
