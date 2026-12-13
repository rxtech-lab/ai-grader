// Package vault stores the complete connection inventory under one random data key.
// The caller serializes file operations under the installation owner lock.
package vault

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/sirily11/ai-grader/internal/localfs"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Version is the supported format version for the encrypted connections vault.
const Version = 1
const name = "connections.vault"
const tempPrefix = ".connections-vault-"
const maxSize = 4 << 20

// Profile describes the connection settings for one gradebook database.
type Profile struct {
	Kind     string `json:"kind"`
	Location string `json:"location"`
	Token    string `json:"token,omitempty"`
}

// Key returns the vault identifier for the profile's database kind.
func (p Profile) Key() string { return "db/" + p.Kind + "/default" }

// Contents holds the profiles, active profile, and per-gradebook submission sources.
type Contents struct {
	Profiles map[string]Profile                     `json:"profiles"`
	Active   string                                 `json:"active"`
	Sources  map[string]map[string]SubmissionSource `json:"submissionSources,omitempty"`
	GitHub   *GitHubConnection                      `json:"github,omitempty"`
}

// GitHubConnection is shared by the local Mac and browser clients.
type GitHubConnection struct {
	ClientID     string `json:"clientId"`
	Login        string `json:"login"`
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken,omitempty"`
	ExpiresAt    int64  `json:"expiresAt,omitempty"`
}

// SubmissionSource belongs to a particular database. Two independent
// gradebooks can use the same course, homework, and student identifiers.
type SubmissionSource struct {
	Path      string `json:"path"`
	Reference string `json:"reference,omitempty"`
}

// Select returns updated contents with the supplied profile active.
func (c Contents) Select(p Profile) Contents {
	key := p.Key()
	if old, ok := c.Profiles[key]; ok && old.databaseLocation() != p.databaseLocation() {
		c.Sources = maps.Clone(c.Sources)
		delete(c.Sources, key)
	}
	c.Profiles = maps.Clone(c.Profiles)
	c.Profiles[key] = p
	c.Active = key
	return c
}

func (p Profile) databaseLocation() string {
	if p.Kind == "postgres" {
		if u, err := url.Parse(p.Location); err == nil && u.User != nil {
			u.User = url.User(u.User.Username())
			return u.String()
		}
	}
	return p.Location
}

// WithSource returns updated contents with the homework's source saved under its profile.
func (c Contents) WithSource(profile, homework string, source SubmissionSource) Contents {
	c.Sources = maps.Clone(c.Sources)
	if c.Sources == nil {
		c.Sources = make(map[string]map[string]SubmissionSource)
	}
	sources := maps.Clone(c.Sources[profile])
	if sources == nil {
		sources = make(map[string]SubmissionSource)
	}
	sources[homework] = source
	c.Sources[profile] = sources
	return c
}

// Header contains only information necessary to request and verify an assertion.
type Header struct {
	Version        int    `json:"version"`
	RPID           string `json:"rpId"`
	UserID         []byte `json:"userId"`
	CredentialID   []byte `json:"credentialId"`
	PublicKey      []byte `json:"publicKey"`
	BackupEligible bool   `json:"backupEligible"`
	Derivation     int    `json:"derivation"`
	Input          []byte `json:"prfInput"`
}

// Envelope stores the credential metadata, wrapped data key, and encrypted connection inventory.
type Envelope struct {
	Header  Header `json:"header"`
	Wrapped []byte `json:"wrappedKey"`
	Data    []byte `json:"ciphertext"`
}

// Opened contains decrypted vault contents and the data key needed to save them.
type Opened struct {
	envelope Envelope
	key      []byte
	Contents Contents
}

// Close clears the decrypted contents and wipes the data key.
func (v *Opened) Close() {
	if v != nil {
		clear(v.key)
		v.key = nil
		v.Contents = Contents{}
	}
}

func aead(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("invalid vault key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func transform(key, input []byte, header Header, purpose string, open bool) ([]byte, error) {
	a, err := aead(key)
	if err != nil {
		return nil, err
	}
	ad, err := json.Marshal(header)
	if err != nil {
		return nil, err
	}
	ad = append(ad, purpose...)
	if open {
		result, err := a.Open(nil, nil, input, ad)
		if err != nil {
			return nil, errors.New("the passkey could not decrypt the saved connections")
		}
		return result, nil
	}
	return a.Seal(nil, nil, input, ad), nil
}

// Stage encrypts the contents and wraps a new data key for the supplied credential.
func Stage(header Header, wrappingKey []byte, contents Contents) (*Envelope, error) {
	key := make([]byte, 32)
	rand.Read(key)
	defer clear(key)
	wrapped, err := transform(wrappingKey, key, header, "/wrap", false)
	if err != nil {
		return nil, err
	}
	data, err := encryptContents(key, header, contents)
	if err != nil {
		return nil, err
	}
	return &Envelope{Header: header, Wrapped: wrapped, Data: data}, nil
}

func encryptContents(key []byte, h Header, contents Contents) ([]byte, error) {
	plain, err := json.Marshal(contents)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return transform(key, plain, h, "/profiles", false)
}

// Unlock unwraps the data key and decrypts the connection inventory.
func (e Envelope) Unlock(wrappingKey []byte) (*Opened, error) {
	if err := e.validate(); err != nil {
		return nil, err
	}
	key, err := transform(wrappingKey, e.Wrapped, e.Header, "/wrap", true)
	if err != nil {
		return nil, err
	}
	v := &Opened{envelope: e, key: key}
	plain, err := transform(key, e.Data, e.Header, "/profiles", true)
	if err == nil {
		defer clear(plain)
		err = json.Unmarshal(plain, &v.Contents)
	}
	if err != nil || v.Contents.Profiles == nil {
		v.Close()
		return nil, errors.New("saved connections are damaged")
	}
	return v, nil
}

func (e Envelope) validate() error {
	h := e.Header
	if h.Version != Version || h.Derivation != 1 || h.RPID != "localhost" || len(h.Input) != 32 || len(h.UserID) != 32 || len(h.CredentialID) == 0 || len(h.PublicKey) == 0 || len(e.Wrapped) != 60 || len(e.Data) < 28 {
		return errors.New("unrecognized or damaged connection vault")
	}
	return nil
}

// Read loads the vault envelope from disk.
func Read(dir string) (*Envelope, error) {
	path := filepath.Join(dir, name)
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || !localfs.Private(path, fi) || fi.Size() > maxSize {
		return nil, errors.New("the connection vault must be a private regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var e Envelope
	if err = json.Unmarshal(data, &e); err != nil {
		return nil, errors.New("saved connection metadata is damaged")
	}
	return &e, e.validate()
}

func syncDir(dir string) error { return localfs.SyncDirectory(dir) }

// Save persists updated contents using the open vault's data key.
func (v *Opened) Save(dir string, next Contents) error {
	return v.save(dir, next, syncDir)
}

func (v *Opened) save(dir string, next Contents, commitDir func(string) error) error {
	e := v.envelope
	data, err := encryptContents(v.key, e.Header, next)
	if err != nil {
		return err
	}
	e.Data = data
	encoded, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if len(encoded) > maxSize {
		return errors.New("saved connections exceed the vault size limit")
	}
	// Keep the prior ciphertext in memory only, in case the directory commit
	// fails after a successful rename. A new enrollment has no previous file.
	prior, err := Read(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err = replaceEnvelope(dir, encoded); err != nil {
		return err
	}
	if err = commitDir(dir); err != nil {
		var restoreErr error
		if prior == nil {
			restoreErr = os.Remove(filepath.Join(dir, name))
		} else {
			previous, _ := json.Marshal(prior)
			restoreErr = replaceEnvelope(dir, previous)
		}
		if restoreErr == nil {
			restoreErr = commitDir(dir)
		}
		if restoreErr != nil {
			return fmt.Errorf("commit connection vault: %v; could not confirm previous selection on disk: %w", err, restoreErr)
		}
		return fmt.Errorf("commit connection vault: %w", err)
	}
	v.envelope = e
	v.Contents = next
	return nil
}

func replaceEnvelope(dir string, encoded []byte) error {
	tmp, err := os.CreateTemp(dir, tempPrefix)
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(encoded); err == nil {
		err = tmp.Sync()
	}
	if err == nil {
		_, err = tmp.Seek(0, io.SeekStart)
		if err == nil {
			var actual []byte
			actual, err = io.ReadAll(tmp)
			if err == nil && !bytes.Equal(encoded, actual) {
				err = errors.New("encrypted save verification failed")
			}
		}
	}
	err = errors.Join(err, tmp.Close())
	if err != nil {
		return err
	}
	return localfs.Replace(tmp.Name(), filepath.Join(dir, name))
}

// DiscardTemps removes interrupted writes. They never become a recovery source.
func DiscardTemps(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	changed := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tempPrefix) {
			if err = os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
			changed = true
		}
	}
	if changed {
		return syncDir(dir)
	}
	return nil
}

// Delete removes only this vault's managed files and commits the directory
// change even on a retry following a failed directory sync.
func Delete(dir string) error {
	if err := DiscardTemps(dir); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncDir(dir)
}
