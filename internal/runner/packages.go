package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/module"
)

type pinnedPackage struct {
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Hashes  []string `json:"hashes,omitempty"`
	Mod     string   `json:"mod,omitempty"`
	Zip     string   `json:"zip,omitempty"`
}
type wheelPin struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Hash    string `json:"hash"`
}

const packagesHelper = "/opt/grader/packages.py"

func packageArgs(action string) []string {
	return []string{"/usr/bin/python3", "-I", packagesHelper, action}
}
func packageRequest(ctx context.Context, h attemptExecutor, action string, body any) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	return h.Exec(ctx, packageArgs(action), bytes.NewReader(raw))
}

var stageName = regexp.MustCompile(`^grader-packages-[a-z0-9_]{8}$`)
var pypiName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,200}$`)
var pypiVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.!+_-]{0,100}$`)
var wheelFilename = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]{1,250}\.whl$`)

func publicBytes(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, errors.New("dependency download exceeds the size limit")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("could not reach the public package registry")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("package registry returned %d", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return nil, errors.New("dependency download exceeds the size limit")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("dependency download exceeds the size limit")
	}
	return raw, nil
}

var goProxyClient = &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 4 || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Host != "storage.googleapis.com" && req.URL.Host != "proxy.golang.org" {
		return http.ErrUseLastResponse
	}
	return nil
}}

// artifactStage holds public archives only, inside this attempt's container.
type artifactStage struct {
	h         attemptExecutor
	name      string
	remaining int64
}

func (s *artifactStage) store(ctx context.Context, relative string, data []byte) error {
	s.remaining -= int64(len(data))
	_, err := s.h.Exec(ctx, append(packageArgs("store"), s.name, relative), bytes.NewReader(data))
	return err
}

func (s *artifactStage) fetchModule(ctx context.Context, p pinnedPackage) error {
	if err := module.Check(p.Name, p.Version); err != nil {
		return errors.New("invalid pinned Go module")
	}
	name, err := module.EscapePath(p.Name)
	if err != nil {
		return err
	}
	version, err := module.EscapeVersion(p.Version)
	if err != nil {
		return err
	}
	prefix := name + "/@v/" + version
	extensions := []string{".mod", ".info"}
	if p.Zip != "" {
		extensions = append(extensions, ".zip")
	}
	for _, ext := range extensions {
		// The Go tool verifies the module's directory hash against go.sum inside
		// the offline container. The host neither extracts nor executes the zip.
		raw, err := publicBytes(ctx, goProxyClient, "https://proxy.golang.org/"+prefix+ext, min(s.remaining, 32<<20))
		if err != nil {
			return err
		}
		if err := s.store(ctx, prefix+ext, raw); err != nil {
			return err
		}
	}
	return nil
}

type pypiFile struct {
	Name    string `json:"filename"`
	Type    string `json:"packagetype"`
	URL     string `json:"url"`
	Digests struct {
		SHA256 string `json:"sha256"`
	} `json:"digests"`
}

func (s *artifactStage) fetchWheel(ctx context.Context, p pinnedPackage) (wheelPin, error) {
	var pin wheelPin
	if !pypiName.MatchString(p.Name) || !pypiVersion.MatchString(p.Version) {
		return pin, errors.New("invalid pinned Python dependency")
	}
	raw, err := publicBytes(ctx, registryClient, "https://pypi.org/pypi/"+p.Name+"/"+p.Version+"/json", 2<<20)
	if err != nil {
		return pin, err
	}
	var listing struct {
		Files []pypiFile `json:"urls"`
	}
	if err = json.Unmarshal(raw, &listing); err != nil {
		return pin, errors.New("invalid PyPI package metadata")
	}
	known := map[string]pypiFile{}
	var names []string
	for _, f := range listing.Files {
		if f.Type != "bdist_wheel" || !wheelFilename.MatchString(f.Name) {
			continue
		}
		if len(p.Hashes) > 0 && !slices.Contains(p.Hashes, f.Digests.SHA256) {
			continue
		}
		known[f.Name] = f
		names = append(names, f.Name)
	}
	if len(names) == 0 || len(names) > 512 {
		return pin, errors.New("expected a bounded set of public wheels matching the requirement hashes")
	}
	selected, err := packageRequest(ctx, s.h, "wheel", map[string]any{"names": names})
	if err != nil {
		return pin, fmt.Errorf("choose Python wheel: %s%w", outputPrefix(selected), err)
	}
	f, ok := known[strings.TrimSpace(selected)]
	if !ok {
		return pin, errors.New("the selected Python wheel is not in PyPI metadata")
	}
	u, err := url.Parse(f.URL)
	if err != nil || u.Scheme != "https" || u.Host != "files.pythonhosted.org" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/packages/") || path.Clean(u.Path) != u.Path || path.Base(u.Path) != f.Name {
		return pin, errors.New("expected a public PyPI wheel download")
	}
	data, err := publicBytes(ctx, registryClient, u.String(), min(s.remaining, 32<<20))
	if err != nil {
		return pin, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != f.Digests.SHA256 {
		return pin, errors.New("Python wheel SHA-256 verification failed")
	}
	return wheelPin{Name: p.Name, Version: p.Version, Hash: f.Digests.SHA256}, s.store(ctx, f.Name, data)
}

func installPackages(ctx context.Context, h attemptExecutor, manager, cwd string) (string, error) {
	out, err := h.Exec(ctx, packageArgs("stage"), nil)
	if err != nil {
		return out, err
	}
	stage := artifactStage{h: h, name: strings.TrimSpace(out), remaining: 128 << 20}
	if !stageName.MatchString(stage.name) {
		return "", errors.New("invalid package staging directory")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		// The container is also discarded by the common attempt teardown.
		_, _ = h.Exec(cleanup, append(packageArgs("clean"), stage.name), nil)
	}()
	var wheels []wheelPin
	for offset := 0; ; {
		out, err = packageRequest(ctx, h, "plan", map[string]any{"manager": manager, "cwd": cwd, "offset": offset})
		if err != nil {
			return out, err
		}
		var page struct {
			Items []pinnedPackage
			Count int
		}
		if err := json.Unmarshal([]byte(out), &page); err != nil || page.Count < offset || page.Count > 256 || len(page.Items) > 4 || len(page.Items) == 0 && page.Count > offset {
			return "", errors.New("invalid or changing package manifest")
		}
		for _, p := range page.Items {
			if err := h.Alive(); err != nil {
				return "", err
			}
			if manager == "go" {
				if err := stage.fetchModule(ctx, p); err != nil {
					return "", err
				}
			} else {
				pin, err := stage.fetchWheel(ctx, p)
				if err != nil {
					return "", err
				}
				wheels = append(wheels, pin)
			}
		}
		offset += len(page.Items)
		if offset >= page.Count {
			break
		}
	}
	return packageRequest(ctx, h, "install", map[string]any{"manager": manager, "cwd": cwd, "stage": stage.name, "wheels": wheels})
}
