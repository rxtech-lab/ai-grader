package vault

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"github.com/sirily11/ai-grader/internal/localfs"
	"os"
	"path/filepath"
	"testing"
)

func testHeader() Header {
	h := Header{Version: Version, Derivation: 1, RPID: "localhost", UserID: make([]byte, 32), Input: make([]byte, 32), CredentialID: []byte("test-id"), PublicKey: []byte("test-public-key")}
	rand.Read(h.UserID)
	rand.Read(h.Input)
	return h
}

func TestEncryptedInventoryAndReset(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "support")
	if err := localfs.EnsureDirectory(dir); err != nil {
		t.Fatal(err)
	}
	p := Profile{Kind: "turso", Location: "libsql://unpublished-grades.example", Token: "test-only-credential"}
	want := Contents{Active: p.Key(), Profiles: map[string]Profile{p.Key(): p}}
	want = want.WithSource(p.Key(), "hw1", SubmissionSource{Path: "/private/hand-ins", Reference: "/private/reference"})
	key := make([]byte, 32)
	rand.Read(key)
	e, err := Stage(testHeader(), key, want)
	if err != nil {
		t.Fatal(err)
	}
	f, err := e.Unlock(key)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = f.Save(dir, want); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{p.Key(), p.Location, p.Token, "turso", "/private/hand-ins", "/private/reference"} {
		if bytes.Contains(before, []byte(value)) {
			t.Fatal("plaintext inventory in saved vault")
		}
	}
	info, _ := os.Stat(path)
	if !localfs.Private(path, info) {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
	if err = f.Save(dir, want); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if bytes.Equal(before, after) {
		t.Fatal("saved envelopes reused a nonce")
	}
	reloaded, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := reloaded.Unlock(key)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	if opened.Contents.Profiles[opened.Contents.Active] != p {
		t.Fatal("failed cold unlock")
	}
	if _, err = reloaded.Unlock(make([]byte, 32)); err == nil {
		t.Fatal("unrelated wrapping key opened the vault")
	}
	reloaded.Header.PublicKey = []byte("replaced")
	if _, err = reloaded.Unlock(key); err == nil {
		t.Fatal("modified header accepted")
	}
	if err = os.WriteFile(filepath.Join(dir, tempPrefix+"interrupted"), before, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "gradebook.db"), []byte("independent gradebook"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = Delete(dir); err != nil {
		t.Fatal(err)
	}
	if err = Delete(dir); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "gradebook.db" {
		t.Fatal("unexpected files after durable reset")
	}
}

func TestSelectionAndSourcesSurviveFailedDirectoryCommit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "support")
	if err := localfs.EnsureDirectory(dir); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	local := Profile{Kind: "sqlite", Location: "/one/gradebook"}
	remote := Profile{Kind: "turso", Location: "libsql://example.test"}
	start := Contents{Profiles: map[string]Profile{local.Key(): local}, Active: local.Key()}
	source := SubmissionSource{Path: "/one/submissions"}
	start = start.WithSource(local.Key(), "hw1", source)
	e, err := Stage(testHeader(), key, start)
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.Unlock(key)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	failCommit := func() func(string) error {
		first := true
		return func(dir string) error {
			if first {
				first = false
				return errors.New("injected directory sync failure")
			}
			return syncDir(dir)
		}
	}
	if err := v.save(dir, start, failCommit()); err == nil {
		t.Fatal("failed enrollment reported success")
	}
	if _, err := Read(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed enrollment left a vault")
	}
	if err := v.Save(dir, start); err != nil {
		t.Fatal(err)
	}
	next := start.Select(remote).WithSource(remote.Key(), "hw1", SubmissionSource{Path: "/two/submissions"})
	if err := v.save(dir, next, failCommit()); err == nil {
		t.Fatal("failed switch reported success")
	}
	stored, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	cold, err := stored.Unlock(key)
	if err != nil {
		t.Fatal(err)
	}
	defer cold.Close()
	if cold.Contents.Active != local.Key() || len(cold.Contents.Profiles) != 1 || cold.Contents.Sources[local.Key()]["hw1"] != source {
		t.Fatal("failed switch changed the saved gradebook or its submission source")
	}
	if v.Contents.Active != local.Key() || v.Contents.Sources[remote.Key()] != nil {
		t.Fatal("failed switch changed live contents")
	}
	edited := local
	edited.Location = "/another/gradebook"
	replaced := next.Select(edited)
	if replaced.Sources[local.Key()] != nil || replaced.Sources[remote.Key()]["hw1"].Path != "/two/submissions" {
		t.Fatal("changing a database reused its previous submissions or affected another profile")
	}
}

func TestVaultRejectsCorruptionAndUnsafeFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "support")
	if err := localfs.EnsureDirectory(dir); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("corrupt vault accepted")
	}
	e, _ := Stage(testHeader(), make([]byte, 32), Contents{Profiles: map[string]Profile{}})
	data, _ := json.Marshal(e)
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := makePublic(p); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("public vault accepted")
	}
	target := filepath.Join(dir, "gradebook")
	if err := os.Rename(p, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("followed a vault symlink")
	}
	if err := Delete(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal("reset touched the link target")
	}
}
