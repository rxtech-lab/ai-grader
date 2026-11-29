package runner

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var registryTarball = regexp.MustCompile(`^/(?:@[A-Za-z0-9_-][A-Za-z0-9._-]*/)?([A-Za-z0-9_-][A-Za-z0-9._-]*)/-/([A-Za-z0-9_.+-]+)\.tgz$`)
var registryClient = &http.Client{
	Timeout:       20 * time.Second,
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
}

func fetchDependency(ctx context.Context, client *http.Client, location, integrity string, remaining int64) ([]byte, error) {
	u, err := url.Parse(location)
	if err != nil || u.Scheme != "https" || u.Host != "registry.npmjs.org" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.EscapedPath() != u.Path {
		return nil, errors.New("expected a public npm registry tarball without credentials or query parameters")
	}
	match := registryTarball.FindStringSubmatch(u.Path)
	if len(match) == 0 || !strings.HasPrefix(match[2], match[1]+"-") {
		return nil, errors.New("invalid npm package tarball path")
	}
	encoded, ok := strings.CutPrefix(integrity, "sha512-")
	digest, err := base64.StdEncoding.DecodeString(encoded)
	if !ok || err != nil || len(digest) != sha512.Size {
		return nil, errors.New("expected a SHA-512 integrity digest in package-lock.json")
	}
	data, err := publicBytes(ctx, client, u.String(), min(remaining, 16<<20))
	if err != nil {
		return nil, err
	}
	sum := sha512.Sum512(data)
	if !bytes.Equal(sum[:], digest) {
		return nil, errors.New("npm dependency integrity check failed")
	}
	return data, nil
}

// Seed npm's content-addressed cache by integrity. Npm consumes these verified
// bytes offline, even for transitive dependencies and platform-specific packages.
const npmCacheScript = `const { pipeline } = require("node:stream/promises");
const cache = require("/usr/local/lib/node_modules/npm/node_modules/cacache");
const integrity = process.argv[1];
pipeline(process.stdin, cache.put.stream("/tmp/grader-npm-cache/_cacache", "grader:" + integrity, { integrity }))
  .catch(e => { console.error(e.message); process.exitCode = 1; });`

func installLocked(ctx context.Context, h attemptExecutor, cwd string) (string, error) {
	var remaining int64 = 64 << 20
	for offset := 0; ; {
		request, _ := json.Marshal(map[string]any{"cwd": cwd, "offset": offset})
		out, err := h.Exec(ctx, helperArgs("npm-plan"), bytes.NewReader(request))
		if err != nil {
			return out, err
		}
		var page struct {
			Items [][2]string
			Count int
		}
		if err := json.Unmarshal([]byte(out), &page); err != nil || page.Count < offset || page.Count > 256 || len(page.Items) > 12 || len(page.Items) == 0 && page.Count > offset {
			return "", errors.New("invalid dependency manifest, or manifest changed during installation")
		}
		for _, item := range page.Items {
			if err := h.Alive(); err != nil {
				return "", err
			}
			data, err := fetchDependency(ctx, registryClient, item[0], item[1], remaining)
			if err != nil {
				return "", err
			}
			remaining -= int64(len(data))
			out, err := h.Exec(ctx, []string{"/usr/local/bin/node", "-e", npmCacheScript, item[1]}, bytes.NewReader(data))
			if err != nil {
				return out, err
			}
		}
		offset += len(page.Items)
		if offset >= page.Count {
			break
		}
	}
	request, _ := json.Marshal(map[string]any{"cwd": cwd})
	return h.Exec(ctx, helperArgs("npm-install"), bytes.NewReader(request))
}
