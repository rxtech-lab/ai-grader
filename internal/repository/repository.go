// Package repository reads source files from GitHub links in student submissions.
package repository

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// ToolName is the name exposed to agents for reading a submission repository.
const ToolName = "read_submission_repository"

var githubLink = regexp.MustCompile(`(?i)https?://(?:www\.)?github\.com/([a-z0-9][a-z0-9-]*)/([a-z0-9_.-]+)(?:/[^\s<>"()\[\]]*)?`)

// Links retains the original file paths and branches in PDF hyperlink targets.
func Links(text string) []string {
	links := githubLink.FindAllString(text, -1)
	slices.Sort(links)
	return slices.Compact(links)
}

// Names returns repository names only. A submission may point to a tree, file,
// commit, or the repository root.
func Names(text string) []string {
	var names []string
	for _, match := range githubLink.FindAllStringSubmatch(text, -1) {
		repo := strings.TrimSuffix(strings.TrimRight(strings.ToLower(match[2]), "."), ".git")
		if repo != "" && repo != "." && repo != ".." {
			names = append(names, strings.ToLower(match[1])+"/"+repo)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Reader handles read-only requests for the repositories attached to one turn.
type Reader []string

// Spec returns the agent tool schema for reading a submission repository.
func (repos Reader) Spec() map[string]any {
	return map[string]any{
		"type": "function", "name": ToolName,
		"description": "Read a submitted public GitHub repository. An empty path lists the root directory. Read the relevant files to evaluate the hand-in. Use ref when the submission specifies a branch, tag or commit. If GitHub reports a rate limit, stop calling repository reads for this attempt and report what could not be verified.",
		"inputSchema": map[string]any{
			"type": "object", "properties": map[string]any{
				"repository": map[string]any{"type": "string", "enum": repos},
				"path":       map[string]string{"type": "string", "description": "Path relative to the repository root"},
				"ref":        map[string]string{"type": "string", "description": "Optional branch, tag or commit"},
			},
			"required": []string{"repository", "path"}, "additionalProperties": false,
		},
	}
}

var client = &http.Client{
	Timeout: 20 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.Host != apiHost || len(via) >= 5 {
			return http.ErrUseLastResponse
		}
		if via[0].Header.Get("Authorization") != "" && req.URL.Path != via[0].URL.Path {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

func (repos Reader) Read(ctx context.Context, args json.RawMessage) (string, error) {
	return repos.read(ctx, args, github)
}

func (repos Reader) read(ctx context.Context, args json.RawMessage, client httpDoer) (string, error) {
	var query struct{ Repository, Path, Ref string }
	if err := json.Unmarshal(args, &query); err != nil {
		return "", err
	}
	name := strings.ToLower(query.Repository)
	if !slices.Contains(repos, name) {
		return "", errors.New("repository is not linked in this submission")
	}
	if query.Path != "" && (!fs.ValidPath(query.Path) || strings.ContainsAny(query.Path, "\\\x00")) {
		return "", errors.New("invalid repository path")
	}
	u := url.URL{Scheme: "https", Host: apiHost, Path: "/repos/" + name + "/contents/" + query.Path}
	if query.Ref != "" {
		u.RawQuery = url.Values{"ref": {query.Ref}}.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github.object+json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub returned %s for %s", resp.Status, name)
	}
	const maxResponse = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return "", err
	}
	if len(body) > maxResponse {
		return "", errors.New("GitHub response is too large to grade")
	}
	var object struct {
		Type, Content, Encoding string
		Entries                 []struct{ Type, Path string }
	}
	if err := json.Unmarshal(body, &object); err != nil {
		return "", err
	}
	if object.Type == "dir" || object.Entries != nil {
		var paths []string
		for _, entry := range object.Entries {
			paths = append(paths, entry.Type+" "+entry.Path)
		}
		return strings.Join(paths, "\n"), nil
	}
	if object.Type != "file" || object.Encoding != "base64" {
		return "", errors.New("expected a directory or a source file under 1 MiB")
	}
	data, err := base64.StdEncoding.DecodeString(object.Content)
	if err != nil {
		return "", err
	}
	if len(data) > 256<<10 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", errors.New("expected a text source file under 256 KiB")
	}
	return string(data), nil
}
