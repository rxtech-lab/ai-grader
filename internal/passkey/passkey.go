// Package passkey binds WebAuthn ceremonies to local UI sessions. The browser
// derives the wrapping key locally. Only the signed assertion and the derived
// key cross the loopback connection.
package passkey

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	wa "github.com/go-webauthn/webauthn/webauthn"
	"github.com/sirily11/ai-grader/internal/vault"
)

const lifetime = 3 * time.Minute

// SessionHeader names the HTTP header that carries the local session token.
const SessionHeader = "X-Grader-Session"

type user struct{ h vault.Header }

func (u user) WebAuthnID() []byte          { return u.h.UserID }
func (u user) WebAuthnName() string        { return "Grader connections" }
func (u user) WebAuthnDisplayName() string { return "Grader saved connections" }
func (u user) WebAuthnCredentials() []wa.Credential {
	if len(u.h.CredentialID) == 0 {
		return nil
	}
	return []wa.Credential{{ID: u.h.CredentialID, PublicKey: u.h.PublicKey, Flags: wa.CredentialFlags{UserVerified: true, BackupEligible: u.h.BackupEligible}}}
}

type flow struct {
	owner, actor, step string
	expires            time.Time
	h                  vault.Header
	data               *wa.SessionData
	envelope           *vault.Envelope
	result             *vault.Opened
	enrolling          bool
	failed             bool
}
type client struct {
	touched time.Time
	desktop bool
}
type ticket struct {
	owner   string
	expires time.Time
}

// Broker coordinates local passkey authentication and unlock sessions.
type Broker struct {
	mu                        sync.Mutex
	dir, origin, desktopToken string
	rp                        *wa.WebAuthn
	saved                     *vault.Envelope
	readErr                   error
	open                      *vault.Opened
	clients                   map[string]client
	tickets                   map[string]ticket
	flows                     map[string]*flow // By initiating session.
}

// New initializes the passkey broker for the local origin.
func New(dir, origin, desktopToken string) (*Broker, error) {
	rp, err := wa.New(&wa.Config{RPID: "localhost", RPDisplayName: "AI Grader", RPOrigins: []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired, ResidentKey: protocol.ResidentKeyRequirementPreferred}})
	if err != nil {
		return nil, err
	}
	b := &Broker{dir: dir, origin: origin, desktopToken: desktopToken, rp: rp, clients: map[string]client{}, tickets: map[string]ticket{}, flows: map[string]*flow{}}
	if err := vault.DiscardTemps(dir); err != nil {
		b.readErr = err
		return b, nil
	}
	b.saved, b.readErr = vault.Read(dir)
	if errors.Is(b.readErr, os.ErrNotExist) {
		b.readErr = nil
	}
	return b, nil
}

// Close releases the broker's resources.
func (b *Broker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.invalidate()
	b.open.Close()
	b.open = nil
}
func (b *Broker) invalidate() {
	for _, f := range b.flows {
		f.result.Close()
	}
	clear(b.flows)
	clear(b.tickets)
}

// Status reports whether the saved vault is locked, open, or failed to load.
func (b *Broker) Status() (locked, unlocked bool, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.saved != nil && b.open == nil, b.open != nil, b.readErr
}

// WithOpen serializes reads and writes with unlock and destructive reset.
func (b *Broker) WithOpen(fn func(*vault.Opened) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.open == nil {
		return errors.New("unlock saved connections first")
	}
	return fn(b.open)
}

// Reset invalidates pending unlocks and removes the saved vault.
func (b *Broker) Reset() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.invalidate()
	if err := vault.Delete(b.dir); err != nil {
		b.readErr = err
		return err
	}
	b.open.Close()
	b.open, b.saved, b.readErr = nil, nil, nil
	return nil
}

func (b *Broker) prune(now time.Time) {
	for k, t := range b.tickets {
		if !now.Before(t.expires) {
			delete(b.tickets, k)
		}
	}
	for k, f := range b.flows {
		if !now.Before(f.expires) {
			f.result.Close()
			delete(b.flows, k)
		}
	}
	for k, c := range b.clients {
		if now.Sub(c.touched) > 24*time.Hour {
			delete(b.clients, k)
		}
	}
}

func (b *Broker) valid(id string) bool {
	c, ok := b.clients[id]
	if ok && time.Since(c.touched) < 24*time.Hour {
		c.touched = time.Now()
		b.clients[id] = c
		return true
	}
	return false
}

// Valid reports whether a request can access the authenticated local service.
func (b *Broker) Valid(r *http.Request) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.valid(r.Header.Get(SessionHeader))
}

type message struct {
	Ticket      string                    `json:"ticket"`
	Desktop     string                    `json:"desktop"`
	Credential  json.RawMessage           `json:"credential"`
	WrappingKey protocol.URLEncodedBase64 `json:"wrappingKey"`
}

type step struct {
	Action  string `json:"action"`
	Options any    `json:"options,omitempty"`
}

func (b *Broker) begin(owner, actor string) (any, error) {
	if b.readErr != nil {
		return nil, b.readErr
	}
	if b.open != nil {
		return nil, errors.New("saved connections are already unlocked")
	}
	for k, old := range b.flows {
		if old.actor == actor || k == owner {
			old.result.Close()
			delete(b.flows, k)
		}
	}
	f := &flow{owner: owner, actor: actor, expires: time.Now().Add(lifetime), envelope: b.saved, enrolling: b.saved == nil}
	b.flows[owner] = f
	if f.enrolling {
		f.h = vault.Header{RPID: "localhost", Version: vault.Version, Derivation: 1, Input: make([]byte, 32), UserID: make([]byte, 32)}
		rand.Read(f.h.Input)
		rand.Read(f.h.UserID)
		opts, data, err := b.rp.BeginRegistration(user{f.h}, wa.WithExtensions(wa.WithExtensionPRFSupport()), wa.WithRegistrationOrigin(b.origin))
		f.data, f.step = data, "register"
		return step{f.step, opts}, err
	}
	f.h = f.envelope.Header
	return b.assertion(f, "unlock")
}

func (b *Broker) assertion(f *flow, action string) (any, error) {
	opts, data, err := b.rp.BeginLogin(user{f.h}, wa.WithLoginOrigin(b.origin), wa.WithUserVerification(protocol.VerificationRequired),
		wa.WithAssertionExtensions(wa.WithExtensionPRF(protocol.PRFValues{First: f.h.Input})))
	f.data, f.step = data, action
	return step{action, opts}, err
}

func (b *Broker) next(actor string, m message) (any, error) {
	var f *flow
	for _, v := range b.flows {
		if v.actor == actor && v.data != nil {
			f = v
			break
		}
	}
	if f == nil {
		return nil, errors.New("this passkey request expired or belongs to another window")
	}
	data := *f.data
	f.data = nil // A response consumes the challenge, including an invalid response.
	defer clear(m.WrappingKey)
	if f.step == "register" {
		p, err := protocol.ParseCredentialCreationResponseBytes(m.Credential)
		if err != nil {
			return nil, errors.New("invalid passkey registration")
		}
		c, err := b.rp.CreateCredential(user{f.h}, data, p)
		if err != nil {
			return nil, errors.New("passkey registration verification failed")
		}
		f.h.CredentialID, f.h.PublicKey, f.h.BackupEligible = c.ID, c.PublicKey, c.Flags.BackupEligible
		return b.assertion(f, "stage")
	}
	p, err := protocol.ParseCredentialRequestResponseBytes(m.Credential)
	if err != nil {
		return nil, errors.New("invalid passkey assertion")
	}
	if _, err = b.rp.ValidateLogin(user{f.h}, data, p); err != nil {
		return nil, errors.New("passkey signature, origin, or user verification failed")
	}
	if len(m.WrappingKey) != 32 {
		return nil, errors.New("this passkey did not return the required PRF result")
	}
	if f.step == "stage" {
		f.envelope, err = vault.Stage(f.h, m.WrappingKey, vault.Contents{Profiles: map[string]vault.Profile{}})
		if err != nil {
			return nil, err
		}
		return b.assertion(f, "confirm")
	}
	f.result, err = f.envelope.Unlock(m.WrappingKey)
	if err != nil {
		return nil, err
	}
	return step{Action: "verified"}, nil
}

func (b *Broker) dispatch(id, action string, m message) (any, error) {
	switch action {
	case "session":
		id := rand.Text()
		b.clients[id] = client{time.Now(), b.desktopToken != "" && subtle.ConstantTimeCompare([]byte(m.Desktop), []byte(b.desktopToken)) == 1}
		return map[string]string{"session": id}, nil
	}
	if !b.valid(id) {
		return nil, errors.New("open a new local Grader session")
	}
	switch action {
	case "begin":
		return b.begin(id, id)
	case "handoff":
		if !b.clients[id].desktop {
			return nil, errors.New("open the system browser from the desktop app")
		}
		if f := b.flows[id]; f != nil {
			f.result.Close()
			delete(b.flows, id)
		}
		for k, t := range b.tickets {
			if t.owner == id {
				delete(b.tickets, k)
			}
		}
		token := rand.Text()
		b.tickets[token] = ticket{id, time.Now().Add(lifetime)}
		return map[string]string{"url": b.origin + "/passkey#" + token}, nil
	case "claim":
		t, ok := b.tickets[m.Ticket]
		if !ok || t.owner == id {
			return nil, errors.New("this browser handoff has expired or was already used")
		}
		delete(b.tickets, m.Ticket)
		return b.begin(t.owner, id)
	case "next":
		return b.next(id, m)
	case "abandon":
		for _, f := range b.flows {
			if f.actor == id {
				f.result.Close()
				f.result = nil
				f.data = nil
				f.failed = true
			}
		}
		return step{Action: "canceled"}, nil
	case "cancel":
		if f := b.flows[id]; f != nil {
			f.result.Close()
			delete(b.flows, id)
		}
		for k, t := range b.tickets {
			if t.owner == id {
				delete(b.tickets, k)
			}
		}
		return step{Action: "canceled"}, nil
	case "complete":
		f := b.flows[id]
		if f == nil {
			for _, t := range b.tickets {
				if t.owner == id {
					return step{Action: "waiting"}, nil
				}
			}
			return nil, errors.New("this passkey completion expired or belongs to another window")
		}
		if f.failed {
			delete(b.flows, id)
			return nil, errors.New("the browser could not finish verification; retry unlock")
		}
		if f.result == nil {
			return step{Action: "waiting"}, nil
		}
		if f.enrolling {
			if b.saved != nil {
				return nil, errors.New("another session already enrolled a passkey")
			}
			if err := f.result.Save(b.dir, f.result.Contents); err != nil {
				return nil, err
			}
		}
		b.open = f.result
		f.result = nil
		b.saved = f.envelope
		b.invalidate()
		return step{Action: "unlocked"}, nil
	}
	return nil, errors.New("unknown passkey action")
}

func (b *Broker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" || r.Header.Get("Origin") != b.origin || "http://"+r.Host != b.origin || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]string{"error": "use this window’s local origin"})
		return
	}
	var m message
	if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&m); err != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prune(time.Now())
	obj, err := b.dispatch(r.Header.Get(SessionHeader), strings.TrimPrefix(r.URL.Path, "/api/passkey/"), m)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		obj = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(obj)
}
