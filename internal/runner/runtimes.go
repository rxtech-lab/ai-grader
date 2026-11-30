package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// Runtime names accepted in Settings.
const (
	RuntimeDocker    = "docker"
	RuntimeContainer = "container"
)

// engine is one container runtime. The Manager reaches it through runtimes,
// which routes by the endpoint persisted with each resource.
type engine interface {
	resolve(context.Context, string) (imageInfo, error)
	list(context.Context, string, string) ([]instance, error)
	create(context.Context, string, string, string, string, imageInfo) error
	stop(context.Context, string, string) error
	tail(context.Context, string, string) (string, string, error)
	remove(context.Context, string, string) error
	exec(context.Context, string, string, []string, io.Reader, io.Writer, io.Writer) error
}

// imageStore manages a runtime's local images for the settings UI.
type imageStore interface {
	info(context.Context) RuntimeInfo
	start(context.Context) error
	images(context.Context) ([]Image, error)
	pull(context.Context, string) error
	removeImage(context.Context, string) error
	notFound(error) bool
}

type runtimes struct {
	docker docker
	apple  appleContainer
}

func (r runtimes) engine(endpoint string) engine {
	if endpoint == appleEndpoint {
		return r.apple
	}
	return r.docker
}

func (r runtimes) resolve(ctx context.Context, runtime, image string) (imageInfo, error) {
	if runtime == RuntimeContainer {
		return r.apple.resolve(ctx, image)
	}
	return r.docker.resolve(ctx, image)
}
func (r runtimes) list(ctx context.Context, endpoint, owner string) ([]instance, error) {
	return r.engine(endpoint).list(ctx, endpoint, owner)
}
func (r runtimes) create(ctx context.Context, owner, rid, path, name string, image imageInfo) error {
	return r.engine(image.endpoint).create(ctx, owner, rid, path, name, image)
}
func (r runtimes) stop(ctx context.Context, endpoint, id string) error {
	return r.engine(endpoint).stop(ctx, endpoint, id)
}
func (r runtimes) tail(ctx context.Context, endpoint, id string) (string, string, error) {
	return r.engine(endpoint).tail(ctx, endpoint, id)
}
func (r runtimes) remove(ctx context.Context, endpoint, id string) error {
	return r.engine(endpoint).remove(ctx, endpoint, id)
}
func (r runtimes) exec(ctx context.Context, endpoint, id string, argv []string, in io.Reader, out, errOut io.Writer) error {
	return r.engine(endpoint).exec(ctx, endpoint, id, argv, in, out, errOut)
}

func runtimeOf(endpoint string) string {
	if endpoint == appleEndpoint {
		return RuntimeContainer
	}
	return RuntimeDocker
}

// RuntimeInfo describes an installed container runtime.
type RuntimeInfo struct {
	Runtime   string `json:"runtime"`
	Name      string `json:"name"`
	Supported bool   `json:"supported"`
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	// Installable means the app can install the runtime itself.
	Installable bool   `json:"installable"`
	Version     string `json:"version,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

// Image is a local image in a container runtime.
type Image struct {
	Reference string `json:"reference"`
	ID        string `json:"id"`
	Digest    string `json:"digest,omitempty"`
	Size      string `json:"size,omitempty"`
	Created   string `json:"created,omitempty"`
}

func store(runtime string) (imageStore, error) {
	switch runtime {
	case RuntimeDocker, "":
		return docker{}, nil
	case RuntimeContainer:
		return appleContainer{}, nil
	}
	return nil, fmt.Errorf("unknown container runtime %q", runtime)
}

// Runtimes reports the version and availability of every supported runtime.
func Runtimes(ctx context.Context) []RuntimeInfo {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out := make(chan RuntimeInfo, 2)
	go func() { out <- docker{}.info(ctx) }()
	go func() { out <- appleContainer{}.info(ctx) }()
	result := []RuntimeInfo{<-out, <-out}
	sort.Slice(result, func(i, j int) bool { return result[i].Runtime == RuntimeDocker && result[j].Runtime != RuntimeDocker })
	return result
}

// StartRuntime starts a runtime's background service when it has one.
func StartRuntime(ctx context.Context, runtime string) error {
	s, err := store(runtime)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	return s.start(ctx)
}

// Images lists the runtime's local images.
func Images(ctx context.Context, runtime string) ([]Image, error) {
	s, err := store(runtime)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	images, err := s.images(ctx)
	if images == nil {
		images = []Image{}
	}
	sort.SliceStable(images, func(i, j int) bool { return images[i].Reference < images[j].Reference })
	return images, err
}

// PullImage downloads the latest copy of an image from its registry and
// returns the resolved digest.
func PullImage(ctx context.Context, runtime, image string) (string, error) {
	s, err := store(runtime)
	if err != nil {
		return "", err
	}
	if !imageName.MatchString(image) {
		return "", errors.New("enter an image name or digest")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := s.pull(ctx, image); err != nil {
		return "", err
	}
	info, err := (runtimes{}).resolve(ctx, runtime, image)
	return info.digest, err
}

// EnsureImage installs a missing registry image in the selected runtime. It
// reuses existing images, including locally built runners.
func EnsureImage(ctx context.Context, runtime, image string) (string, error) {
	s, err := store(runtime)
	if err != nil {
		return "", err
	}
	if !imageName.MatchString(image) {
		return "", errors.New("enter a grading image name or digest")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	result, err := (runtimes{}).resolve(ctx, runtime, image)
	if err == nil {
		return result.digest, nil
	}
	if !s.notFound(err) {
		return "", err
	}
	if image == DefaultImage {
		tool := "docker"
		if runtime == RuntimeContainer {
			tool = "container"
		}
		return "", fmt.Errorf("build the local grading image with %s build -t %s runners/solidity, or choose a published grading image", tool, DefaultImage)
	}
	if err := s.pull(ctx, image); err != nil {
		return "", err
	}
	result, err = (runtimes{}).resolve(ctx, runtime, image)
	return result.digest, err
}

// RemoveImage deletes a local image. Runtimes refuse images that containers still use.
func RemoveImage(ctx context.Context, runtime, image string) error {
	s, err := store(runtime)
	if err != nil {
		return err
	}
	if !imageName.MatchString(image) {
		return errors.New("choose an image to remove")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return s.removeImage(ctx, image)
}

// --- Docker image management ---

func (docker) info(ctx context.Context) RuntimeInfo {
	info := RuntimeInfo{Runtime: RuntimeDocker, Name: "Docker", Supported: true}
	if _, err := exec.LookPath("docker"); err != nil {
		info.Detail = "Install Docker Desktop or another local Docker engine."
		return info
	}
	info.Installed = true
	if client, err := dockerOutput(ctx, "", "version", "--format", "{{.Client.Version}}"); err == nil {
		info.Version = client
	}
	endpoint, err := dockerEndpoint(ctx)
	if err == nil {
		var server string
		if server, err = dockerOutput(ctx, endpoint, "version", "--format", "{{.Server.Version}}"); err == nil {
			info.Running, info.Version = true, server
		}
	}
	if err != nil {
		info.Detail = "Start Docker to manage images and run code."
	}
	return info
}

func (docker) start(context.Context) error {
	return errors.New("start Docker Desktop or your Docker engine")
}

func (docker) images(ctx context.Context) ([]Image, error) {
	endpoint, err := dockerEndpoint(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := dockerOutput(ctx, endpoint, "image", "ls", "--no-trunc", "--digests", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	var out []Image
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(raw))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var row struct{ Repository, Tag, Digest, ID, Size, CreatedAt string }
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			return nil, fmt.Errorf("read Docker image list: %w", err)
		}
		ref := row.ID
		if row.Repository != "" && row.Repository != "<none>" {
			ref = row.Repository
			if row.Tag != "" && row.Tag != "<none>" {
				ref += ":" + row.Tag
			} else if row.Digest != "" && row.Digest != "<none>" {
				ref += "@" + row.Digest
			}
		}
		if seen[ref] {
			continue
		}
		seen[ref] = true
		digest := row.Digest
		if digest == "<none>" {
			digest = ""
		}
		out = append(out, Image{Reference: ref, ID: row.ID, Digest: digest, Size: row.Size, Created: row.CreatedAt})
	}
	return out, sc.Err()
}

func (docker) pull(ctx context.Context, image string) error {
	endpoint, err := dockerEndpoint(ctx)
	if err != nil {
		return err
	}
	_, err = dockerOutput(ctx, endpoint, "image", "pull", "--quiet", "--", image)
	return err
}

func (docker) removeImage(ctx context.Context, image string) error {
	endpoint, err := dockerEndpoint(ctx)
	if err != nil {
		return err
	}
	_, err = dockerOutput(ctx, endpoint, "image", "rm", "--", image)
	return err
}

func (docker) notFound(err error) bool {
	return strings.Contains(err.Error(), "No such image:") || strings.Contains(err.Error(), "No such object:")
}

// humanSize formats bytes like the Docker CLI (decimal units).
func humanSize(n int64) string {
	if n <= 0 {
		return ""
	}
	units := []string{"B", "kB", "MB", "GB", "TB"}
	value, unit := float64(n), 0
	for value >= 1000 && unit < len(units)-1 {
		value /= 1000
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%dB", n)
	}
	return fmt.Sprintf("%.3g%s", value, units[unit])
}
