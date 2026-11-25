package agent

import (
	"archive/zip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHTTPSGroupReferenceSuppliesLabeledEvidence(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/download" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		z := zip.NewWriter(w)
		f, err := z.Create("teams.csv")
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := f.Write([]byte("Indigo,0042,Ada")); err != nil {
			t.Error(err)
		}
		if err := z.Close(); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	transport := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = transport })
	path := filepath.Join(t.TempDir(), "report.txt")
	if err := os.WriteFile(path, []byte("shared answer"), 0600); err != nil {
		t.Fatal(err)
	}
	parts, err := submissionInputs(context.Background(), []string{path}, t.TempDir(), server.URL+"/download?signature=hidden")
	if err != nil || len(parts) != 2 || !strings.Contains(parts[0].Text, "shared answer") || !strings.Contains(parts[1].Text, "Instructor group reference") || !strings.Contains(parts[1].Text, "download.zip/teams.csv") || !strings.Contains(parts[1].Text, "Indigo,0042,Ada") || strings.Contains(parts[1].Text, "signature") {
		t.Fatalf("reference inputs: %+v, %v", parts, err)
	}
	if _, err := submissionInputs(context.Background(), []string{path}, t.TempDir(), server.URL+"/missing"); err == nil {
		t.Fatal("missing reference accepted")
	}
	if _, err := submissionInputs(context.Background(), nil, t.TempDir(), server.URL+"/download"); err == nil {
		t.Fatal("graded a reference without a submission")
	}
}
