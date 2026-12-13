package repository

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestResolveSubmittedCommit(t *testing.T) {
	const sha = "7fd1a60b01f91b314f59955a4e4d4e80d8edf11d"
	for _, ref := range []string{sha, strings.ToUpper(sha), "HEAD", "homework/one", "v1"} {
		t.Run(ref, func(t *testing.T) {
			lookups := 0
			c := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				lookups++
				branch := ref
				if ref == "HEAD" {
					branch = ""
				}
				if r.URL.Host != "api.github.com" || r.URL.Path != "/repos/school/hand-in/commits" || r.URL.Query().Get("sha") != branch {
					t.Fatalf("unexpected ref lookup %s", r.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`[{"sha":"` + sha + `"}]`))}, nil
			})}
			got, err := resolveCommit(t.Context(), c, "school/hand-in", ref)
			if err != nil || got != sha || (lookups == 0) != strings.EqualFold(ref, sha) {
				t.Fatalf("resolved %q with %d GitHub API requests: %v", got, lookups, err)
			}
		})
	}
}

func TestCheckoutPackSize(t *testing.T) {
	const sha = "7fd1a60b01f91b314f59955a4e4d4e80d8edf11d"
	const chunk = 8187 // 8 KiB packet, including the length header and sideband byte.
	data := make([]byte, chunk)
	packet := append([]byte("2000\x01"), data...)
	for _, test := range []struct {
		name string
		size int
		end  string
		fail string
	}{
		{"above old limit", (32 << 20) + 1, "0000", ""},
		{"at limit", maxPack, "0000", ""},
		{"above limit", maxPack + 1, "0000", "repository pack exceeds 256 MiB"},
		{"missing terminator", 4, "", "incomplete Git pack response"},
	} {
		t.Run(test.name, func(t *testing.T) {
			// Split the pack signature between packets and interleave progress.
			parts := []io.Reader{strings.NewReader("000dpackfile\n0007\x01PA0006\x02.0007\x01CK")}
			remaining := test.size - 4
			for ; remaining >= chunk; remaining -= chunk {
				parts = append(parts, bytes.NewReader(packet))
			}
			if remaining > 0 {
				parts = append(parts, strings.NewReader(fmt.Sprintf("%04x\x01", remaining+5)), bytes.NewReader(data[:remaining]))
			}
			parts = append(parts, strings.NewReader(test.end))
			c := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodPost || req.URL.String() != "https://github.com/school/hand-in.git/git-upload-pack" {
					t.Fatalf("unexpected pack request: %s %s", req.Method, req.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(io.MultiReader(parts...))}, nil
			})}
			got, err := (Reader{"school/hand-in"}).checkoutPack(t.Context(), "school/hand-in", sha, io.Discard, c)
			if test.fail != "" {
				if err == nil || !strings.Contains(err.Error(), test.fail) || got != "" {
					t.Fatalf("checkout returned %q, %v, want %q", got, err, test.fail)
				}
			} else if err != nil || got != sha {
				t.Fatalf("checkout returned %q, %v", got, err)
			}
		})
	}
}

func TestReadAttachedRepository(t *testing.T) {
	repos := Reader(Names("https://github.com/School/Hand-in.git and https://github.com/school/hand-in/blob/lesson/answer.go"))
	if !slices.Equal(repos, []string{"school/hand-in"}) {
		t.Fatalf("unexpected repositories %v", repos)
	}
	requests := 0
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "api.github.com" || r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL)
		}
		var body string
		switch r.URL.RequestURI() {
		case "/repos/school/hand-in/contents/":
			body = `{"type":"dir","entries":[{"type":"file","path":"answer.go"}]}`
		case "/repos/school/hand-in/contents/answer.go?ref=lesson":
			body = `{"type":"file","content":"cGFja2FnZSBtYWluCg==","encoding":"base64"}`
		default:
			t.Fatalf("unexpected path %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	for args, want := range map[string]string{
		`{"repository":"school/hand-in","path":""}`:                         "file answer.go",
		`{"repository":"school/hand-in","path":"answer.go","ref":"lesson"}`: "package main\n",
	} {
		got, err := repos.read(context.Background(), []byte(args), client)
		if err != nil || got != want {
			t.Fatalf("read %s: %q, %v", args, got, err)
		}
	}
	for _, args := range []string{`{"repository":"someone/else"}`, `{"repository":"school/hand-in","path":"../other"}`} {
		if _, err := repos.read(context.Background(), []byte(args), client); err == nil {
			t.Fatalf("accepted %s", args)
		}
	}
	if requests != 2 {
		t.Fatalf("unexpected network request count %d", requests)
	}
}
