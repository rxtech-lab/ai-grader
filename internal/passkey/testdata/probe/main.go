// Minimal packaged-app fixture. Only this test binary exposes the handoff
// delivery probe, and it uses a disposable directory supplied by its harness.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"github.com/sirily11/ai-grader/internal/passkey"
	"github.com/sirily11/ai-grader/internal/vault"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "test loopback listener")
	flag.Bool("no-open", true, "compatibility with desktop wrapper")
	flag.Parse()
	dir := os.Getenv("GRADER_PROBE_DIR")
	if dir == "" {
		panic("missing isolated probe directory")
	}
	l, err := net.Listen("tcp", *addr)
	if err != nil {
		panic(err)
	}
	origin := fmt.Sprintf("http://localhost:%d", l.Addr().(*net.TCPAddr).Port)
	token := os.Getenv("GRADER_DESKTOP_LAUNCH_TOKEN")
	b, err := passkey.New(dir, origin, token)
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/passkey/", b)
	mux.HandleFunc("GET /client.js", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, filepath.Join(dir, "client.js")) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Host != origin[7:] {
			http.Redirect(w, r, origin+"/", http.StatusFound)
			return
		}
		locked, _, _ := b.Status()
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<!doctype html><meta charset=utf-8><title>Grader passkey verification</title><p id=status>Ready</p><script type=module>
		import * as client from "/client.js"; window.probe=client;
		if (window.graderDesktop && %t) {
		  client.browserHandoff(new AbortController().signal).then(()=>client.localPost("/marker",{}, "GET")).then(m=>document.querySelector("p").textContent=m).catch(e=>document.querySelector("p").textContent=e.message);
		} else if (location.pathname==="/passkey" && location.hash) {
		  await fetch("/delivered",{method:"POST",body:location.hash.slice(1)});
		  document.querySelector("p").textContent="The test received the desktop handoff. You may close this tab.";
		}
		</script>`, locked)
	})
	mux.HandleFunc("POST /delivered", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != origin {
			http.Error(w, "origin", 403)
			return
		}
		token, err := io.ReadAll(io.LimitReader(r.Body, 129))
		if err == nil && len(token) >= 20 && len(token) <= 128 {
			_ = os.WriteFile(filepath.Join(dir, "delivered"), token, 0600)
		}
	})
	mux.HandleFunc("/marker", func(w http.ResponseWriter, r *http.Request) {
		if !b.Valid(r) {
			http.Error(w, "session", 403)
			return
		}
		err := b.WithOpen(func(v *vault.Opened) error {
			if r.Method == "POST" {
				return v.Save(dir, vault.Contents{Profiles: map[string]vault.Profile{"db/sqlite/default": {Kind: "sqlite", Location: "private-gradebook-marker"}}, Active: "db/sqlite/default"})
			}
			value := v.Contents.Profiles[v.Contents.Active].Location
			if value == "private-gradebook-marker" {
				_ = os.WriteFile(filepath.Join(dir, "verified"), []byte("verified"), 0600)
			}
			return json.NewEncoder(w).Encode(value)
		})
		if err != nil {
			http.Error(w, "locked", 403)
		} else if r.Method == "POST" {
			fmt.Fprint(w, "{}")
		}
	})
	if err = os.WriteFile(filepath.Join(dir, "origin"), []byte(origin), 0600); err != nil {
		panic(err)
	}
	fmt.Printf("GRADER_DESKTOP %s %s\n", token, origin)
	if err = http.Serve(l, mux); err != nil {
		panic(err)
	}
}
