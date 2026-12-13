package runner

import (
	"context"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirily11/ai-grader/internal/repository"
)

func connectAttempt(t *testing.T, h attemptExecutor, repos repository.Reader) *mcp.ClientSession {
	t.Helper()
	server := NewToolServer(h, repos)
	c, s := mcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), s, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "grading-test", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), c, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

type testExecutor struct {
	expired  bool
	calls    int
	deadline time.Time
}

func (e *testExecutor) Alive() error {
	if e.expired {
		return errors.New("expired")
	}
	return nil
}
func (e *testExecutor) Context(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}
func (e *testExecutor) Exec(ctx context.Context, _ []string, _ io.Reader) (string, error) {
	e.calls++
	e.deadline, _ = ctx.Deadline()
	return "fixture", nil
}

func call(t *testing.T, s *mcp.ClientSession, name string, args map[string]any) (string, error) {
	t.Helper()
	reply, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, part := range reply.Content {
		if p, ok := part.(*mcp.TextContent); ok {
			out.WriteString(p.Text)
		}
	}
	if reply.IsError {
		return "", errors.New(out.String())
	}
	return out.String(), nil
}

func TestPrivateGradingTools(t *testing.T) {
	h := new(testExecutor)
	s := connectAttempt(t, h, repository.Reader{"octocat/hello-world"})
	tools, err := s.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 9 {
		t.Fatalf("tools: %v, %v", tools, err)
	}
	args := map[string]any{"language": "python", "code": "print(9)"}
	if output, err := call(t, s, ToolName, args); err != nil || output != "fixture" {
		t.Fatalf("call: %q, %v", output, err)
	}
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{ToolName, map[string]any{"language": "xyz", "code": "test"}},
		{"list_grading_files", map[string]any{"handle": "another-attempt"}},
		{"clone_submission_repository", map[string]any{"repository": "someone/else", "path": "repo", "ref": "main"}},
	} {
		if _, err := call(t, s, tc.name, tc.args); err == nil {
			t.Fatalf("accepted %s %+v", tc.name, tc.args)
		}
	}
	h.expired = true
	if _, err := call(t, s, ToolName, args); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("late invocation: %v", err)
	}
	if h.calls != 1 {
		t.Fatalf("received %d executions", h.calls)
	}
}

type registryTransport func(*http.Request) (*http.Response, error)

func (f registryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCloneToolAllowsLongerGitDownload(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = registryTransport(func(req *http.Request) (*http.Response, error) {
		deadline, _ := req.Context().Deadline()
		if budget := time.Until(deadline); budget <= 4*time.Minute || budget > 5*time.Minute {
			t.Errorf("Git HTTP request has %s remaining, want approximately five minutes", budget)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("000dpackfile\n0009\x01PACK0000"))}, nil
	})

	h := new(testExecutor)
	s := connectAttempt(t, h, repository.Reader{"octocat/hello-world"})
	args := map[string]any{"repository": "octocat/hello-world", "ref": "7fd1a60b01f91b314f59955a4e4d4e80d8edf11d", "path": "project"}
	if _, err := call(t, s, cloneRepositoryTool, args); err != nil {
		t.Fatal(err)
	}
	if budget := time.Until(h.deadline); budget <= 6*time.Minute || budget > 7*time.Minute {
		t.Fatalf("clone tool has %s remaining, want approximately seven minutes", budget)
	}
	if _, err := call(t, s, ToolName, map[string]any{"language": "python", "code": "print(1)"}); err != nil {
		t.Fatal(err)
	}
	if budget := time.Until(h.deadline); budget <= time.Minute || budget > 2*time.Minute {
		t.Fatalf("ordinary tool has %s remaining, want approximately two minutes", budget)
	}
}

func TestRegistryBroker(t *testing.T) {
	reads := 0
	client := &http.Client{Transport: registryTransport(func(r *http.Request) (*http.Response, error) {
		reads++
		if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "registry.npmjs.org" || r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected outbound request: %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("fixture"))}, nil
	})}
	sum := sha512.Sum512([]byte("fixture"))
	digest := "sha512-" + base64.StdEncoding.EncodeToString(sum[:])
	good := "https://registry.npmjs.org/@scope/pkg/-/pkg-1.0.0.tgz"
	for _, link := range []string{"http://registry.npmjs.org/pkg/-/pkg-1.tgz", "https://localhost/pkg/-/pkg-1.tgz", good + "?credential=123", "https://registry.npmjs.org/a/../pkg/-/pkg-1.tgz"} {
		if _, err := fetchDependency(t.Context(), client, link, digest, 100); err == nil {
			t.Fatalf("accepted %q", link)
		}
	}
	if reads != 0 {
		t.Fatal("contacted registry for invalid URLs")
	}
	if _, err := fetchDependency(t.Context(), client, good, digest, 4); err == nil {
		t.Fatal("download cap ignored")
	}
	if output, err := fetchDependency(t.Context(), client, good, digest, 100); err != nil || string(output) != "fixture" {
		t.Fatalf("package %q: %v", output, err)
	}
	sum = sha512.Sum512([]byte("wrong"))
	if _, err := fetchDependency(t.Context(), client, good, "sha512-"+base64.StdEncoding.EncodeToString(sum[:]), 100); err == nil {
		t.Fatal("invalid digest accepted")
	}
}

// Uses the production scheduler handle, private MCP transport, registry broker
// and pinned image. Public GitHub/npm fixtures are read-only.
func TestDockerRuntimes(t *testing.T) {
	if os.Getenv("GRADER_TEST_DOCKER") != "1" {
		t.Skip("set GRADER_TEST_DOCKER=1 after building ai-grader-runner:local")
	}
	m, err := OpenManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := m.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	settings := m.Settings()
	settings.Enabled = true
	if image := os.Getenv("GRADER_TEST_IMAGE"); image != "" {
		settings.Image = image
	}
	if err := m.Configure(t.Context(), settings, false); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h, _ := m.Reserve(ctx, cancel, "runner fixture", "student")
	if h == nil {
		t.Fatal("attempt did not receive a slot")
	}
	t.Cleanup(func() {
		if err := h.Finish(nil); err != nil {
			t.Error(err)
		}
	})
	if err := h.Start(ctx); err != nil {
		t.Fatal(err)
	}
	s := connectAttempt(t, h, repository.Reader{"octocat/hello-world"})
	must := func(name string, args map[string]any) string {
		t.Helper()
		out, err := call(t, s, name, args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return out
	}
	for _, snippet := range []struct{ lang, src string }{
		{"python", "print(9)"}, {"javascript", "console.log(9)"}, {"bun", "console.log(9)"},
		{"typescript", "const x:number=9; console.log(x)"}, {"c", "#include <stdio.h>\nint main(){puts(\"9\");}"},
		{"cpp", "#include <iostream>\nint main(){std::cout << 9;}"},
		{"go", "package main\nimport \"fmt\"\nfunc main(){fmt.Println(9)}"},
		{"solidity", "require('/opt/grader/solidity.cjs')"},
	} {
		t.Log("Checking", snippet.lang)
		got := must(ToolName, map[string]any{"language": snippet.lang, "code": snippet.src})
		want := "9"
		if snippet.lang == "solidity" {
			want = "Solidity compile, deploy and call passed"
		}
		if !strings.Contains(got, want) {
			t.Fatalf("%s output %q", snippet.lang, got)
		}
	}
	dir := "project"
	run := func(args ...string) string {
		return must("execute_grading_command", map[string]any{"cwd": dir, "argv": args})
	}
	online := os.Getenv("GRADER_TEST_PUBLIC_FETCH") == "1"
	if online {
		sha := "7fd1a60b01f91b314f59955a4e4d4e80d8edf11d"
		must("clone_submission_repository", map[string]any{"ref": sha, "repository": "octocat/hello-world", "path": dir})
		if got := strings.TrimSpace(run("git", "rev-parse", "HEAD")); got != sha {
			t.Errorf("checkout = %s", got)
		}
	} else {
		must("execute_grading_command", map[string]any{"argv": []string{"mkdir", dir}})
	}
	write := func(path, content string) {
		must("write_grading_file", map[string]any{"path": dir + "/" + path, "content": content})
	}
	write("check.cjs", "console.log(3+4);")
	must("edit_grading_file", map[string]any{"path": dir + "/check.cjs", "old": "3+4", "new": "4+5"})
	if got := must("read_grading_file", map[string]any{"path": dir + "/check.cjs"}); !strings.Contains(got, "4+5") {
		t.Fatal(got)
	}
	if online {
		write("package.json", `{"name":"fixture","version":"1.0.0","dependencies":{"is-number":"7.0.0"}}`)
		write("package-lock.json", `{"name":"fixture","version":"1.0.0","lockfileVersion":3,"packages":{"":{"name":"fixture","version":"1.0.0","dependencies":{"is-number":"7.0.0"}},"node_modules/is-number":{"version":"7.0.0","resolved":"https://registry.npmjs.org/is-number/-/is-number-7.0.0.tgz","integrity":"sha512-41Cifkg6e8TylSpdtTpeLVMqvSBEVzTttHvERD741+pnZ8ANv0004MRL43QKPDlK9cGvNp6NZWZUBlbGXYxxng=="}}}`)
		must("install_grading_dependencies", map[string]any{"cwd": dir})
		if got := run("node", "-e", "console.log(require('is-number')(9))"); strings.TrimSpace(got) != "true" {
			t.Fatal(got)
		}
		write("requirements.txt", "colorama==0.4.6 --hash=sha256:4f1d9991f5acc0ca119f9d443620b77f9d6b33703e51011c16baf57afb285fc6")
		must("install_grading_dependencies", map[string]any{"cwd": dir, "manager": "pip"})
		if got := run("python3", "-c", "import colorama; print(colorama.__version__)"); strings.TrimSpace(got) != "0.4.6" {
			t.Fatal(got)
		}
		write("go.mod", "module fixture.local/check\n\ngo 1.23\n\nrequire github.com/google/uuid v1.6.0\n")
		write("go.sum", "github.com/google/uuid v1.6.0 h1:NIvaJDMOsjHA8n1jAhLSgzrAzy1Hgr+hNrb57e+94F0=\ngithub.com/google/uuid v1.6.0/go.mod h1:TIyPZe4MgqvfeYDBFedMoGGpEw/LqOeaOT+nhxU+yHo=\n")
		write("main.go", "package main\nimport (\"fmt\"; \"github.com/google/uuid\")\nfunc main(){fmt.Print(uuid.Nil.String())}")
		must("install_grading_dependencies", map[string]any{"cwd": dir, "manager": "go"})
		if got := run("go", "run", "."); strings.TrimSpace(got) != "00000000-0000-0000-0000-000000000000" {
			t.Fatal(got)
		}
	}
	if got := run("node", "check.cjs"); strings.TrimSpace(got) != "9" {
		t.Fatal(got)
	}
	must("delete_grading_file", map[string]any{"path": dir + "/check.cjs"})
	if got := must("list_grading_files", map[string]any{"path": dir}); strings.Contains(got, "check.cjs") {
		t.Fatal(got)
	}
	run("ln", "-s", "/etc", "outside")
	if _, err := call(t, s, "read_grading_file", map[string]any{"path": dir + "/outside/passwd"}); err == nil {
		t.Fatal("symlink was followed")
	}
}
