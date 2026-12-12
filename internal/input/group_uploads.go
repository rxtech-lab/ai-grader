package input

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
)

// UniqueGroupUploads collapses identical hand-ins, independent of Canvas
// filenames and attachment order. A shared attachment alone (e.g. starter
// code) is not evidence that two different reports belong to one team.
func UniqueGroupUploads(subs []grader.Submission, records []grader.Record) ([]grader.Submission, error) {
	saved := map[string]bool{}
	for _, r := range records {
		if r.GroupKey != "" {
			saved[r.GroupKey] = true
		}
	}
	seen := map[string]int{}
	var unique []grader.Submission
	fingerprints := map[string]string{}
	for _, sub := range subs {
		paths := sub.Files()
		// Keep an existing gradebook key even if a later import sorts differently.
		for i, p := range paths {
			if saved[p] {
				paths[0], paths[i] = p, paths[0]
				break
			}
		}
		files, hashes, err := uniqueFiles(paths)
		if err != nil {
			return nil, err
		}
		sub.Path, sub.AdditionalPaths = files[0], files[1:]
		for i, path := range files {
			fingerprints[path] = hashes[i]
		}
		sub.ContentIDs = fingerprints
		slices.Sort(hashes)
		key := strings.Join(hashes, "/")
		if i, ok := seen[key]; ok && !(saved[sub.Path] && saved[unique[i].Path]) {
			if saved[sub.Path] {
				unique[i], sub = sub, unique[i]
			}
			unique[i].CanvasLate = unique[i].CanvasLate || sub.CanvasLate
			if sub.ModifiedAt.After(unique[i].ModifiedAt) {
				unique[i].ModifiedAt = sub.ModifiedAt
			}
			continue
		}
		seen[key] = len(unique)
		unique = append(unique, sub)
	}
	return unique, nil
}

// DistinctGroupFiles removes repeated attachments across confirmed uploads.
// Keep the full path list in storage to recognize the uploaders on reopening.
func DistinctGroupFiles(paths []string, fingerprints map[string]string) []string {
	if len(paths) < 2 || len(fingerprints) == 0 {
		return paths
	}
	seen := map[string]bool{}
	var files []string
	for _, p := range paths {
		key := fingerprints[p]
		if key != "" && seen[key] {
			continue
		}
		seen[key] = true
		files = append(files, p)
	}
	return files
}

func uniqueFiles(paths []string) ([]string, []string, error) {
	var files, hashes []string
	seen := map[string]bool{}
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			return nil, nil, err
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		f.Close()
		if err != nil {
			return nil, nil, err
		}
		key := fmt.Sprintf("%x", h.Sum(nil))
		if n == 0 {
			key = "empty:" + path
		}
		if !seen[key] {
			files = append(files, path)
			hashes = append(hashes, key)
			seen[key] = true
		}
	}
	return files, hashes, nil
}
