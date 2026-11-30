package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// appleEndpoint marks resources owned by Apple's container runtime, which is
// a single local service per user rather than a socket the app can choose.
const appleEndpoint = "apple-container:local"

// appleContainer drives github.com/apple/container. Each container is a
// lightweight VM; IDs are the names the Manager assigns.
type appleContainer struct{}

var appleID = regexp.MustCompile(`^grader-[0-9a-f]{12}-[0-9a-f]{32}$`)

func appleSupported() bool { return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" }

func appleBinary() (string, error) {
	if !appleSupported() {
		return "", errors.New("Apple container requires a Mac with Apple silicon")
	}
	if path, err := exec.LookPath("container"); err == nil {
		return path, nil
	}
	for _, path := range []string{"/usr/local/bin/container", "/opt/homebrew/bin/container"} {
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			return path, nil
		}
	}
	return "", errors.New("install Apple container from github.com/apple/container")
}

func appleCommand(ctx context.Context, args ...string) (*exec.Cmd, error) {
	bin, err := appleBinary()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = 2 * time.Second
	return cmd, nil
}

func appleOutput(ctx context.Context, args ...string) (string, error) {
	cmd, err := appleCommand(ctx, args...)
	if err != nil {
		return "", err
	}
	out, diag := tailBuffer{limit: 4 << 20}, tailBuffer{limit: 2048}
	cmd.Stdout, cmd.Stderr = &out, &diag
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("container %s: %w %s", args[0], err, strings.TrimSpace(diag.String()))
	}
	if out.truncated {
		return "", errors.New("container response exceeded its size limit")
	}
	return strings.TrimSpace(string(out.data)), nil
}

type appleImage struct {
	ID            string `json:"id"`
	Configuration struct {
		Name         string          `json:"name"`
		CreationDate json.RawMessage `json:"creationDate"`
		Descriptor   struct {
			Digest string `json:"digest"`
		} `json:"descriptor"`
	} `json:"configuration"`
	Variants []struct {
		Platform struct {
			OS           string `json:"os"`
			Architecture string `json:"architecture"`
		} `json:"platform"`
		Size int64 `json:"size"`
	} `json:"variants"`
}

func (img appleImage) size() int64 {
	var fallback int64
	for _, v := range img.Variants {
		if v.Platform.OS == "linux" && v.Platform.Architecture == "arm64" {
			return v.Size
		}
		if fallback == 0 && v.Platform.OS != "unknown" {
			fallback = v.Size
		}
	}
	return fallback
}

// created decodes Swift's default Date encoding (seconds since 2001) or an
// ISO 8601 string.
func (img appleImage) created() string {
	raw := img.Configuration.CreationDate
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var seconds float64
	if json.Unmarshal(raw, &seconds) == nil && seconds != 0 {
		ref := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
		return ref.Add(time.Duration(seconds * float64(time.Second))).Format(time.RFC3339)
	}
	return ""
}

func (appleContainer) resolve(ctx context.Context, image string) (imageInfo, error) {
	raw, err := appleOutput(ctx, "image", "inspect", image)
	if err != nil {
		return imageInfo{}, err
	}
	var meta []appleImage
	if err := json.Unmarshal([]byte(raw), &meta); err != nil || len(meta) != 1 {
		return imageInfo{}, errors.New("container returned an invalid image description")
	}
	name, digest := meta[0].Configuration.Name, meta[0].Configuration.Descriptor.Digest
	if name == "" || !imageName.MatchString(name) || !strings.HasPrefix(digest, "sha256:") || !dockerID.MatchString(strings.TrimPrefix(digest, "sha256:")) {
		return imageInfo{}, errors.New("container returned an invalid image digest")
	}
	return imageInfo{endpoint: appleEndpoint, id: name, digest: digest}, nil
}

type appleInstance struct {
	ID            string `json:"id"`
	Configuration struct {
		ID     string            `json:"id"`
		Labels map[string]string `json:"labels"`
	} `json:"configuration"`
	Status struct {
		State string `json:"state"`
	} `json:"status"`
}

func appleInstances(ctx context.Context, args ...string) ([]appleInstance, error) {
	raw, err := appleOutput(ctx, args...)
	if err != nil {
		return nil, err
	}
	var items []appleInstance
	if raw == "" {
		return items, nil
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf("read container list: %w", err)
	}
	return items, nil
}

func (appleContainer) list(ctx context.Context, _, owner string) ([]instance, error) {
	items, err := appleInstances(ctx, "list", "--all", "--format", "json")
	if err != nil {
		return nil, err
	}
	out := []instance{}
	for _, item := range items {
		if item.Configuration.Labels[ownerLabel] != owner {
			continue
		}
		id := item.Configuration.ID
		if id == "" {
			id = item.ID
		}
		rid := item.Configuration.Labels[resourceLabel]
		if !appleID.MatchString(id) || !resourceID.MatchString(rid) {
			return nil, errors.New("invalid app-owned container label")
		}
		out = append(out, instance{id: id, resource: rid, running: item.Status.State == "running"})
	}
	return out, nil
}

func (appleContainer) create(ctx context.Context, owner, rid, path, name string, image imageInfo) error {
	if !appleID.MatchString(name) {
		return errors.New("invalid grading container name")
	}
	uid, gid := workspaceUser()
	// Each container is its own VM. Networking is disabled so submissions run
	// offline; if the runtime cannot honor that, creation fails closed.
	_, err := appleOutput(ctx, "create", "--name", name, "--label", ownerLabel+"="+owner, "--label", resourceLabel+"="+rid,
		"--network", "none", "--read-only", "--init", "--cap-drop", "ALL",
		"--user", strconv.Itoa(uid)+":"+strconv.Itoa(gid), "--cpus", "1", "--memory", "768M",
		"--tmpfs", "/tmp:size=256M,mode=1777", "--env", "HOME=/tmp", "--env", "GOCACHE=/tmp/go-cache", "--env", "GOMAXPROCS=2",
		"--mount", "type=bind,source="+path+",target=/workspace", "--workdir", "/workspace",
		"--entrypoint", "/bin/sleep", image.id, "infinity")
	if err != nil {
		return err
	}
	_, err = appleOutput(ctx, "start", name)
	return err
}

func (appleContainer) stop(ctx context.Context, _, id string) error {
	if _, err := appleOutput(ctx, "stop", "--time", "1", id); err != nil {
		return err
	}
	items, err := appleInstances(ctx, "inspect", id)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Status.State == "running" {
			return errors.New("container is still running")
		}
	}
	return nil
}

func (appleContainer) tail(ctx context.Context, _, id string) (string, string, error) {
	cmd, err := appleCommand(ctx, "logs", "-n", "200", id)
	if err != nil {
		return "", "", err
	}
	out, diag := tailBuffer{limit: 32 << 10}, tailBuffer{limit: 32 << 10}
	cmd.Stdout, cmd.Stderr = &out, &diag
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("read container logs: %w", err)
	}
	return out.String(), diag.String(), nil
}

func (appleContainer) remove(ctx context.Context, _, id string) error {
	_, err := appleOutput(ctx, "delete", "--force", id)
	return err
}

func (appleContainer) exec(ctx context.Context, _, id string, argv []string, input io.Reader, stdout, stderr io.Writer) error {
	args := []string{"exec", "--interactive", "--workdir", "/workspace", id, "/usr/bin/timeout", "--kill-after=2s", "--", "45s"}
	cmd, err := appleCommand(ctx, append(args, argv...)...)
	if err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = input, stdout, stderr
	return cmd.Run()
}

// --- image management ---

func (appleContainer) info(ctx context.Context) RuntimeInfo {
	info := RuntimeInfo{Runtime: RuntimeContainer, Name: "Apple container", Supported: appleSupported()}
	if !info.Supported {
		info.Detail = "Apple container requires a Mac with Apple silicon."
		return info
	}
	if _, err := appleBinary(); err != nil {
		info.Installable = true
		info.Detail = "Install Apple container to run grading containers as lightweight VMs."
		return info
	}
	info.Installed = true
	if version, err := appleOutput(ctx, "--version"); err == nil {
		version = strings.TrimPrefix(version, "container CLI version ")
		version = strings.TrimPrefix(version, "container version ")
		info.Version = version
	}
	if _, err := appleOutput(ctx, "system", "status"); err == nil {
		info.Running = true
	} else {
		info.Detail = "Start the container service to manage images and run code."
	}
	return info
}

func (appleContainer) start(ctx context.Context) error {
	_, err := appleOutput(ctx, "system", "start", "--enable-kernel-install")
	return err
}

func (appleContainer) images(ctx context.Context) ([]Image, error) {
	raw, err := appleOutput(ctx, "image", "list", "--format", "json")
	if err != nil {
		return nil, err
	}
	var items []appleImage
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &items); err != nil {
			return nil, fmt.Errorf("read container image list: %w", err)
		}
	}
	out := make([]Image, 0, len(items))
	for _, item := range items {
		out = append(out, Image{
			Reference: item.Configuration.Name, ID: item.ID, Digest: item.Configuration.Descriptor.Digest,
			Size: humanSize(item.size()), Created: item.created(),
		})
	}
	return out, nil
}

func (appleContainer) pull(ctx context.Context, image string) error {
	_, err := appleOutput(ctx, "image", "pull", "--progress", "none", image)
	return err
}

func (appleContainer) removeImage(ctx context.Context, image string) error {
	_, err := appleOutput(ctx, "image", "delete", image)
	return err
}

func (appleContainer) notFound(err error) bool {
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "not found") || strings.Contains(text, "notfound") || strings.Contains(text, "does not exist")
}
