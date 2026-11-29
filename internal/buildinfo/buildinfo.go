// Package buildinfo exposes the same immutable build record to the CLI,
// desktop About, release checks, and bundled release notes.
package buildinfo

import (
	"encoding/base64"
	"encoding/json"
	"runtime/debug"
)

// Record describes the version and source of a grader build.
type Record struct {
	Version      string `json:"version"`
	Commit       string `json:"commit"`
	Channel      string `json:"channel"`
	Build        int64  `json:"build"`
	NotesVersion string `json:"notesVersion"`
	Notes        string `json:"notes"`
}

// encoded is set once by the build script. Unstamped local builds still
// identify their revision when Go's VCS metadata is available.
var encoded string

// Current returns the build record embedded in the running service.
func Current() Record {
	if encoded != "" {
		data, err := base64.StdEncoding.DecodeString(encoded)
		var record Record
		if err != nil || json.Unmarshal(data, &record) != nil || record.Commit == "" || record.Version == "" {
			panic("invalid embedded build record")
		}
		return record
	}
	r := Record{Version: "0.0.0-dev", Commit: "unknown", Channel: "development"}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				r.Commit = s.Value
			}
		}
	}
	return r
}
