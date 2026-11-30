package storage

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/sirily11/ai-grader/internal/localfs"
	"github.com/sirily11/ai-grader/internal/vault"
	"github.com/tursodatabase/libsql-client-go/libsql"

	_ "modernc.org/sqlite" // import registers the SQLite driver for local gradebooks.
)

// Open is the explicit SQLite CLI and existing-caller entry point. It may
// create an empty destination. Profile-driven activation requires consent.
func Open(ctx context.Context, path, token string) (*Store, error) {
	if strings.Contains(path, "://") && !strings.HasPrefix(path, "file:") {
		db, _, err := Activate(ctx, vault.Profile{Kind: "turso", Location: path, Token: token}, true)
		return db, err
	}
	db, _, err := ActivateSQLiteCLI(ctx, path)
	return db, err
}

// ActivateSQLiteCLI also accepts the explicit command line's SQLite DSN
// formats. Saved profiles and drafts always use validated local filenames.
func ActivateSQLiteCLI(ctx context.Context, path string) (*Store, []int, error) {
	if path == "" {
		path = "grader.db"
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		return Activate(ctx, vault.Profile{Kind: "sqlite", Location: path}, true)
	}
	var dsn string
	if path == ":memory:" {
		dsn = path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	} else {
		u, err := url.Parse(path)
		if err != nil || (u.Host != "" && u.Host != "localhost") || u.User != nil || u.Fragment != "" {
			return nil, nil, errors.New("choose a local SQLite file URI")
		}
		u.Host = ""
		values, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return nil, nil, errors.New("invalid SQLite file URI options")
		}
		values.Add("_pragma", "foreign_keys(1)")
		values.Add("_pragma", "busy_timeout(5000)")
		u.RawQuery = values.Encode()
		dsn = u.String()
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	versions, err := s.Migrate(ctx, true)
	if err != nil {
		s.Close()
		return nil, versions, err
	}
	return s, versions, nil
}

// SQLitePath validates a setup draft and resolves its path for future launches.
func SQLitePath(location string) (string, error) {
	if strings.TrimSpace(location) == "" || strings.ContainsRune(location, 0) || strings.HasPrefix(location, "file:") || location == ":memory:" || strings.Contains(location, "://") {
		return "", errors.New("choose a server-local SQLite file")
	}
	return filepath.Abs(location)
}

func inspectPath(path string) (missing, writable bool, err error) {
	st, err := os.Stat(path)
	switch {
	case err == nil:
		if !st.Mode().IsRegular() {
			return false, false, errors.New("choose a regular SQLite file")
		}
		return false, canWrite(path, false) && canWrite(filepath.Dir(path), true), nil
	case !errors.Is(err, os.ErrNotExist):
		return false, false, err
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return false, false, errors.New("the SQLite destination is an unavailable link")
	}
	parent := filepath.Dir(path)
	st, err = os.Stat(parent)
	if err != nil || !st.IsDir() {
		return false, false, errors.New("choose a file in an existing directory")
	}
	return true, canWrite(parent, true), nil
}

// Connect opens an existing target without applying migrations or creating it.
func Connect(ctx context.Context, p vault.Profile) (*Store, error) {
	return connect(ctx, p, false)
}

func connect(ctx context.Context, p vault.Profile, readOnly bool) (*Store, error) {
	var db *sql.DB
	var err error
	s := &Store{}
	switch p.Kind {
	case "sqlite":
		path, e := SQLitePath(p.Location)
		if e != nil {
			return nil, e
		}
		values := url.Values{"mode": {"rw"}, "_pragma": {"foreign_keys(1)", "busy_timeout(5000)"}}
		if readOnly {
			values.Set("mode", "ro")
			values.Add("_pragma", "query_only(1)")
		}
		uri := localfs.FileURL(path)
		uri.RawQuery = values.Encode()
		dsn := uri.String()
		db, err = sql.Open("sqlite", dsn)
		if err == nil {
			db.SetMaxOpenConns(1)
		}
	case "turso":
		u, e := url.Parse(p.Location)
		if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "libsql" && u.Scheme != "https" && !(u.Scheme == "http" && loopback(u.Hostname()))) {
			return nil, errors.New("enter a libsql or HTTPS database URL and a separate token")
		}
		var opts []libsql.Option
		if p.Token != "" {
			opts = append(opts, libsql.WithAuthToken(p.Token))
		}
		conn, e := libsql.NewConnector(u.String(), opts...)
		if e != nil {
			return nil, errors.New("invalid libSQL connection settings")
		}
		s.authToken = p.Token
		s.turso = true
		s.readOnlyToken = readOnlyLibSQLToken(p.Token)
		db = sql.OpenDB(resilientConnector{conn})
		db.SetConnMaxIdleTime(30 * time.Second)
	case "postgres":
		cfg, e := postgresConfig(p.Location)
		if e != nil {
			return nil, e
		}
		conn, e := pq.NewConnectorConfig(cfg)
		if e != nil {
			return nil, errors.New("invalid PostgreSQL connection settings")
		}
		db = sql.OpenDB(conn)
		s.postgres = true
		s.authToken = cfg.Password
	default:
		return nil, errors.New("unknown database type")
	}
	if err != nil {
		return nil, err
	}
	s.db = db
	var ping int
	if err = db.QueryRowContext(ctx, "SELECT 1").Scan(&ping); err != nil {
		db.Close()
		s.redact(&err)
		return nil, err
	}
	return s, nil
}

// A database server authenticates the token even during a probe. Decode its
// declared read-only scope only to disqualify a profile, never to grant access.
func readOnlyLibSQLToken(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var claims struct {
		Access string                     `json:"a"`
		Scopes map[string]json.RawMessage `json:"p"`
	}
	if json.Unmarshal(raw, &claims) != nil {
		return false
	}
	rw := claims.Scopes["rw"] != nil || claims.Scopes["rwa"] != nil || claims.Scopes["ddl"] != nil || claims.Access == "rw"
	ro := claims.Scopes["ro"] != nil || claims.Scopes["roa"] != nil || claims.Access == "ro" || claims.Access == "roa"
	return ro && !rw
}

func loopback(host string) bool { return host == "localhost" || net.ParseIP(host).IsLoopback() }

// Build a profile-only libpq configuration. The standard DSN parser merges
// database passwords, services, and TLS settings from the process environment.
func postgresConfig(location string) (pq.Config, error) {
	u, err := url.Parse(location)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" || u.User == nil || u.User.Username() == "" || len(u.Path) < 2 || u.Fragment != "" {
		return pq.Config{}, errors.New("enter a PostgreSQL URL with a host, user and database name")
	}
	password, _ := u.User.Password()
	cfg := pq.Config{Host: u.Hostname(), Port: 5432, User: u.User.Username(), Password: password, Database: strings.TrimPrefix(u.Path, "/"),
		Passfile: filepath.Join(os.DevNull, "pgpass"), SSLMode: "verify-full", SSLSNI: true, ApplicationName: "AI Grader", ConnectTimeout: 8 * time.Second,
		ClientEncoding: "UTF8", Datestyle: "ISO, MDY", MinProtocolVersion: "3.0", MaxProtocolVersion: "3.0", Runtime: map[string]string{}}
	if port := u.Port(); port != "" {
		n, e := strconv.ParseUint(port, 10, 16)
		if e != nil || n == 0 {
			return cfg, errors.New("invalid PostgreSQL port")
		}
		cfg.Port = uint16(n)
	}
	options, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return cfg, errors.New("invalid PostgreSQL URL parameters")
	}
	for k, values := range options {
		if len(values) != 1 {
			return cfg, errors.New("a PostgreSQL option was supplied more than once")
		}
		v := values[0]
		switch k {
		case "sslmode":
			switch v {
			case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
				cfg.SSLMode = pq.SSLMode(v)
			default:
				return cfg, errors.New("invalid PostgreSQL sslmode")
			}
		case "sslrootcert":
			if v == "" {
				return cfg, errors.New("enter a PostgreSQL root certificate path or system")
			}
			cfg.SSLRootCert = v
		case "sslcert":
			cfg.SSLCert = v
		case "sslkey":
			cfg.SSLKey = v
		case "sslnegotiation":
			if v != "direct" && v != "postgres" {
				return cfg, errors.New("invalid PostgreSQL TLS negotiation")
			}
			cfg.SSLNegotiation = pq.SSLNegotiation(v)
		case "search_path", "application_name":
			cfg.Runtime[k] = v
		case "connect_timeout":
			n, e := strconv.Atoi(v)
			if e != nil || n < 1 || n > 120 {
				return cfg, errors.New("invalid PostgreSQL connection timeout")
			}
			cfg.ConnectTimeout = time.Duration(n) * time.Second
		default:
			return cfg, errors.New("unsupported PostgreSQL connection option")
		}
	}
	if (cfg.SSLCert == "") != (cfg.SSLKey == "") {
		return cfg, errors.New("supply both the PostgreSQL client certificate and its private key")
	}
	if cfg.SSLCert == "" {
		// lib/pq otherwise checks the OS user's .postgresql directory.
		cfg.SSLCert = filepath.Join(os.DevNull, "client.crt")
	} else {
		for _, file := range []string{cfg.SSLCert, cfg.SSLKey} {
			if st, err := os.Stat(file); err != nil || !st.Mode().IsRegular() {
				return cfg, errors.New("the PostgreSQL client certificate or private key file is unavailable")
			}
		}
	}
	if cfg.SSLRootCert == "system" && cfg.SSLMode != "verify-full" {
		return cfg, errors.New("sslrootcert=system needs sslmode=verify-full")
	}
	if cfg.SSLRootCert == "" {
		// Certificate-verifying modes use the system roots by default.
		// For explicit non-verifying modes, suppress local root.crt discovery.
		cfg.SSLRootCert = filepath.Join(os.DevNull, "root.crt")
		if cfg.SSLMode == "verify-full" || cfg.SSLMode == "verify-ca" {
			cfg.SSLRootCert = "system"
		}
	}
	if cfg.SSLNegotiation == "direct" && (cfg.SSLMode == "allow" || cfg.SSLMode == "prefer" || cfg.SSLMode == "disable") {
		return cfg, errors.New("direct TLS needs sslmode=require, verify-ca or verify-full")
	}
	return cfg, nil
}

func permissionError(err error) bool {
	var pg *pq.Error
	if errors.As(err, &pg) {
		return pg.Code == "42501" || pg.Code == "25006" || pg.Code == "28000" || pg.Code == "28P01"
	}
	if errors.Is(err, os.ErrPermission) {
		return true
	}
	message := strings.ToLower(err.Error())
	for _, s := range []string{"error code 401", "error code 403", "not authorized", "unauthorized", "permission denied", "read-only", "readonly", "authentication failed"} {
		if strings.Contains(message, s) {
			return true
		}
	}
	return false
}

func permissionMessage() error {
	return errors.New("the connection lacks permission to open or update this gradebook")
}
func contextError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if permissionError(err) {
		return permissionMessage()
	}
	return fmt.Errorf("inspect database: %w", err)
}
