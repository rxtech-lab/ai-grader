// Package repository resolves only public repositories linked by the student.
package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const maxPack = 32 << 20

var commitID = regexp.MustCompile("^[0-9a-f]{40}$")

// CheckoutPack resolves ref once and fetches the objects for that exact commit.
// The host brokers requests to fixed GitHub endpoints. The Git indexer,
// checkout filters and all student files stay in the offline attempt container.
func (repos Reader) CheckoutPack(ctx context.Context, name, ref string) (string, []byte, error) {
	return repos.checkoutPack(ctx, name, ref, client)
}

func (repos Reader) checkoutPack(ctx context.Context, name, ref string, c *http.Client) (string, []byte, error) {
	name = strings.ToLower(name)
	if !slices.Contains(repos, name) {
		return "", nil, errors.New("repository is not linked in this submission")
	}
	if ref == "" || len(ref) > 255 || strings.ContainsAny(ref, "\x00\r\n") {
		return "", nil, errors.New("select a submitted branch, tag or commit, or HEAD for the default branch")
	}
	sha, err := resolveCommit(ctx, c, name, ref)
	if err != nil {
		return "", nil, err
	}
	// Git protocol v2 stateless shallow fetch, no repository URL supplied by a tool caller.
	packet := func(line string) string { return fmt.Sprintf("%04x%s", 4+len(line), line) }
	body := packet("command=fetch\n") + "0001" + packet("no-progress\n") + packet("ofs-delta\n") + packet("deepen 1\n") + packet("want "+sha+"\n") + packet("done\n") + "0000"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://github.com/"+name+".git/git-upload-pack", strings.NewReader(body))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Git-Protocol", "version=2")
	req.Header.Set("Content-Type", "application/x-git-upload-pack-request")
	req.Header.Set("Accept", "application/x-git-upload-pack-result")
	resp, err := c.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("fetch submitted commit: GitHub returned %d", resp.StatusCode)
	}
	pack, err := readPack(io.LimitReader(resp.Body, maxPack+1<<20))
	return sha, pack, err
}

func resolveCommit(ctx context.Context, c *http.Client, name, ref string) (string, error) {
	if sha := strings.ToLower(ref); commitID.MatchString(sha) {
		return sha, nil
	}
	query := url.Values{"per_page": {"1"}}
	if ref != "HEAD" {
		query.Set("sha", ref)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+name+"/commits?"+query.Encode(), nil)
	if err != nil {
		return "", err
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("resolve submitted ref: GitHub returned %d", resp.StatusCode)
	}
	var commits []struct{ SHA string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&commits); err != nil || len(commits) != 1 || !commitID.MatchString(commits[0].SHA) {
		return "", errors.New("GitHub did not return a commit for this ref")
	}
	return commits[0].SHA, nil
}

func readPack(r io.Reader) ([]byte, error) {
	var out bytes.Buffer
	var header [4]byte
	var payload [65516]byte
	packfile := false
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return nil, errors.New("incomplete Git pack response")
		}
		n, err := strconv.ParseUint(string(header[:]), 16, 16)
		if err != nil {
			return nil, errors.New("invalid Git packet length")
		}
		if n == 0 || n == 2 {
			break
		}
		if n == 1 {
			continue
		}
		if n < 5 || n > uint64(len(payload))+4 {
			return nil, errors.New("invalid Git packet")
		}
		b := payload[:n-4]
		if _, err := io.ReadFull(r, b); err != nil {
			return nil, err
		}
		if !packfile {
			if bytes.Equal(b, []byte("packfile\n")) {
				packfile = true
			}
			continue
		}
		switch b[0] {
		case 1:
			if out.Len()+len(b)-1 > maxPack {
				return nil, errors.New("repository pack exceeds 32 MiB")
			}
			out.Write(b[1:])
		case 2: // Progress, excluded from the retained grading log.
		default:
			return nil, errors.New("GitHub could not provide the selected commit")
		}
	}
	if !bytes.HasPrefix(out.Bytes(), []byte("PACK")) {
		return nil, errors.New("Git response contained no packfile")
	}
	return out.Bytes(), nil
}
