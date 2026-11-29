package bootstrap

import (
	"bufio"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/sirily11/ai-grader/internal/vault"
)

// Read only after the teacher chooses Import. Values are data: interpolation,
// shell expressions, includes, and unrelated environment settings are ignored.
func importLegacy(workspace string) (vault.Profile, error) {
	path := filepath.Join(workspace, ".env")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return vault.Profile{}, errors.New("choose a regular legacy file no larger than 1 MiB")
	}
	f, err := os.OpenInRoot(workspace, ".env")
	if err != nil {
		return vault.Profile{}, errors.New("could not open the legacy .env file")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return vault.Profile{}, errors.New("the legacy file changed; retry import")
	}
	fields := map[string]string{}
	scanner := bufio.NewScanner(io.LimitReader(f, 1<<20))
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(scanner.Text()), "export "))
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || (k != "TURSO_DATABASE_URL" && k != "TURSO_AUTH_TOKEN" && k != "DATABASE_URL" && k != "SQLITE_PATH") {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == 39) && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		fields[k] = v
	}
	if err := scanner.Err(); err != nil {
		return vault.Profile{}, errors.New("could not read the legacy fields")
	}
	if loc := fields["TURSO_DATABASE_URL"]; loc != "" {
		if !strings.HasPrefix(loc, "file:") && strings.Contains(loc, "://") {
			return vault.Profile{Kind: "turso", Location: loc, Token: fields["TURSO_AUTH_TOKEN"]}, nil
		}
		fields["SQLITE_PATH"] = loc
	}
	if loc := fields["DATABASE_URL"]; strings.HasPrefix(loc, "postgresql://") || strings.HasPrefix(loc, "postgres://") {
		return vault.Profile{Kind: "postgres", Location: loc}, nil
	}
	if loc := fields["SQLITE_PATH"]; loc != "" {
		if strings.HasPrefix(loc, "file:") {
			u, err := url.Parse(loc)
			if err != nil || (u.Host != "" && u.Host != "localhost") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return vault.Profile{}, errors.New("choose the local SQLite file explicitly to import a URI with options")
			}
			loc = u.Path
			if u.Opaque != "" {
				loc, err = url.PathUnescape(u.Opaque)
				if err != nil {
					return vault.Profile{}, errors.New("invalid legacy SQLite path")
				}
			}
		}
		if loc == "" || loc == ":memory:" {
			return vault.Profile{}, errors.New("choose a persistent SQLite file")
		}
		if !filepath.IsAbs(loc) {
			loc = filepath.Join(workspace, loc)
		}
		return vault.Profile{Kind: "sqlite", Location: loc}, nil
	}
	return vault.Profile{}, errors.New("no recognized database fields in the legacy file")
}
