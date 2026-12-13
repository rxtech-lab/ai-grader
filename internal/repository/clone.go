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

const maxPackMiB = 256
const maxPack = maxPackMiB << 20

var commitID = regexp.MustCompile("^[0-9a-f]{40}$")

// CheckoutPack resolves ref once and writes the shallow pack for that commit to dst.
// The host brokers requests to fixed GitHub endpoints. The Git indexer,
// checkout filters and all student files stay in the offline attempt container.
// Discard the destination if the fetch fails.
func (repos Reader) CheckoutPack(ctx context.Context, name, ref string, dst io.Writer) (string, error) {
	return repos.checkoutPack(ctx, name, ref, dst, github)
}

func (repos Reader) checkoutPack(ctx context.Context, name, ref string, dst io.Writer, c httpDoer) (string, error) {
	name = strings.ToLower(name)
	if !slices.Contains(repos, name) {
		return "", errors.New("repository is not linked in this submission")
	}
	if ref == "" || len(ref) > 255 || strings.ContainsAny(ref, "\x00\r\n") {
		return "", errors.New("select a submitted branch, tag or commit, or HEAD for the default branch")
	}
	sha, err := resolveCommit(ctx, c, name, ref)
	if err != nil {
		return "", err
	}
	// Git protocol v2 stateless shallow fetch, no repository URL supplied by a tool caller.
	packet := func(line string) string { return fmt.Sprintf("%04x%s", 4+len(line), line) }
	body := packet("command=fetch\n") + "0001" + packet("no-progress\n") + packet("ofs-delta\n") + packet("deepen 1\n") + packet("want "+sha+"\n") + packet("done\n") + "0000"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://github.com/"+name+".git/git-upload-pack", strings.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Git-Protocol", "version=2")
	req.Header.Set("Content-Type", "application/x-git-upload-pack-request")
	req.Header.Set("Accept", "application/x-git-upload-pack-result")
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch submitted commit: GitHub returned %d", resp.StatusCode)
	}
	// Allow for packet framing and metadata while bounding the full response.
	if err := writePack(dst, io.LimitReader(resp.Body, maxPack+(1<<20))); err != nil {
		return "", err
	}
	return sha, nil
}

func resolveCommit(ctx context.Context, c httpDoer, name, ref string) (string, error) {
	if sha := strings.ToLower(ref); commitID.MatchString(sha) {
		return sha, nil
	}
	query := url.Values{"per_page": {"1"}}
	if ref != "HEAD" {
		query.Set("sha", ref)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+apiHost+"/repos/"+name+"/commits?"+query.Encode(), nil)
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

func writePack(dst io.Writer, r io.Reader) error {
	var header [4]byte
	var payload [65516]byte
	var magic [4]byte
	written := 0
	packfile := false
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return fmt.Errorf("incomplete Git pack response: %w", err)
		}
		n, err := strconv.ParseUint(string(header[:]), 16, 16)
		if err != nil {
			return errors.New("invalid Git packet length")
		}
		if n == 0 || n == 2 {
			break
		}
		if n == 1 {
			continue
		}
		if n < 5 || n > uint64(len(payload))+4 {
			return errors.New("invalid Git packet")
		}
		b := payload[:n-4]
		if _, err := io.ReadFull(r, b); err != nil {
			return fmt.Errorf("incomplete Git pack response: %w", err)
		}
		if !packfile {
			if bytes.Equal(b, []byte("packfile\n")) {
				packfile = true
			}
			continue
		}
		switch b[0] {
		case 1:
			data := b[1:]
			if written+len(data) > maxPack {
				return fmt.Errorf("repository pack exceeds %d MiB; read the submitted files individually or use uploaded source", maxPackMiB)
			}
			if written < len(magic) {
				copy(magic[written:], data)
			}
			if _, err := dst.Write(data); err != nil {
				return fmt.Errorf("stage repository pack: %w", err)
			}
			written += len(data)
		case 2: // Progress, excluded from the retained grading log.
		default:
			return errors.New("GitHub could not provide the selected commit")
		}
	}
	if string(magic[:]) != "PACK" {
		return errors.New("Git response contained no packfile")
	}
	return nil
}
