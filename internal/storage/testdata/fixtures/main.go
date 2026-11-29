// Command fixtures runs disposable password-authenticated PostgreSQL and
// JWT-authenticated libSQL databases until it receives an interrupt. Only the
// newly created, private output file contains the connection profiles.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sirily11/ai-grader/internal/storage"
	"github.com/sirily11/ai-grader/internal/vault"
)

// The fixture certificate is scoped to loopback. Grader must honor the saved
// root CA and verify the endpoint, even when reached through the test proxy.
func postgresTLS(dir string) error {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	cert := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "Grader loopback fixture"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, DNSNames: []string{"localhost"},
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	if err != nil {
		return err
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "server.crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "server.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded}), 0600)
}

func run(ctx context.Context, out string) error {
	dir, err := os.MkdirTemp("", "grader-database-fixtures-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	tlsDir := filepath.Join(dir, "postgres-tls")
	if err = os.Mkdir(tlsDir, 0700); err != nil {
		return err
	}
	if err = postgresTLS(tlsDir); err != nil {
		return err
	}
	secret := rand.Text()
	start := exec.CommandContext(ctx, "docker", "run", "--rm", "--detach", "--tmpfs", "/var/lib/postgresql/data",
		"--mount", "type=bind,source="+tlsDir+",target=/grader-tls,readonly",
		"-e", "POSTGRES_PASSWORD", "-e", "POSTGRES_USER=grader", "-e", "POSTGRES_DB=gradebook", "-p", "127.0.0.1::5432",
		"postgres:17", "sh", "-ec", `install -m 600 -o postgres -g postgres /grader-tls/server.key /tmp/fixture.key
install -m 600 -o postgres -g postgres /grader-tls/server.crt /tmp/fixture.crt
exec docker-entrypoint.sh postgres -c ssl=on -c ssl_cert_file=/tmp/fixture.crt -c ssl_key_file=/tmp/fixture.key`)
	start.Env = append(os.Environ(), "POSTGRES_PASSWORD="+secret)
	start.Stderr = os.Stderr
	output, err := start.Output()
	if err != nil {
		return fmt.Errorf("start PostgreSQL fixture: %w", err)
	}
	id := strings.TrimSpace(string(output))
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		_ = exec.CommandContext(cleanup, "docker", "rm", "-f", id).Run()
	}()
	address, err := exec.CommandContext(ctx, "docker", "port", id, "5432/tcp").Output()
	if err != nil {
		return err
	}
	ssl := url.Values{"sslmode": {"verify-full"}, "sslrootcert": {filepath.Join(tlsDir, "server.crt")}}
	pg := vault.Profile{Kind: "postgres", Location: "postgres://grader:" + secret + "@" + strings.TrimSpace(string(address)) + "/gradebook?" + ssl.Encode()}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	pubBytes, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return err
	}
	keyFile := filepath.Join(dir, "test.pub")
	if err = os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubBytes}), 0600); err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := ln.Addr().String()
	ln.Close()
	cmd := exec.Command("sqld", "--db-path", filepath.Join(dir, "libsql"), "--http-listen-addr", addr, "--auth-jwt-key-file", keyFile)
	log, err := os.Create(filepath.Join(dir, "sqld.log"))
	if err != nil {
		return err
	}
	defer log.Close()
	cmd.Stderr, cmd.Stdout = log, log
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	token, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{"a": "rw", "exp": time.Now().Add(24 * time.Hour).Unix()}).SignedString(priv)
	if err != nil {
		return err
	}
	remote := vault.Profile{Kind: "turso", Location: "http://" + addr, Token: token}
	readToken, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{"a": "ro", "exp": time.Now().Add(24 * time.Hour).Unix()}).SignedString(priv)
	if err != nil {
		return err
	}
	readonly := remote
	readonly.Token = readToken
	for _, p := range []vault.Profile{pg, remote} {
		deadline := time.Now().Add(30 * time.Second)
		for {
			result, e := storage.Probe(ctx, p)
			if e == nil && result.Kind == "empty" {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("%s fixture did not become ready (%s): %v", p.Kind, result.Kind, e)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(out)
	err = json.NewEncoder(f).Encode(map[string]vault.Profile{"sqlite": {Kind: "sqlite", Location: filepath.Join(dir, "fixture.db")}, "postgres": pg, "turso": remote, "tursoReadOnly": readonly})
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	fmt.Println("Disposable authenticated PostgreSQL and libSQL fixtures are ready.")
	<-ctx.Done()
	return nil
}

func main() {
	out := flag.String("out", "", "new private JSON file for test profiles")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "supply -out")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
