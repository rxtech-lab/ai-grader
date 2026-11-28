package web

import (
	"bytes"
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
	"github.com/xuri/excelize/v2"
)

func TestBrowserReportDownload(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	class, err := db.CreateClass(ctx, "Test class", []grader.Student{{ID: "0017", Name: "Sample Student"}})
	if err != nil {
		t.Fatal(err)
	}
	app := New(ctx, Options{DB: db, Workspace: t.TempDir()})
	defer app.Close()
	handler := app.Handler()

	for _, format := range []string{"csv", "xlsx"} {
		t.Run(format, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{"name": "class/測試", "format": format,
				"plan": map[string]any{"classIds": []int64{class.ID}, "rosterOnly": true}})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "http://localhost/api/export/downloads", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			var ticket struct{ URL string }
			if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &ticket) != nil || !strings.HasPrefix(ticket.URL, "/api/export/downloads/") {
				t.Fatalf("prepare download: %d %s", res.Code, res.Body)
			}
			req = httptest.NewRequest(http.MethodGet, "http://localhost"+ticket.URL, nil)
			res = httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			kind, params, err := mime.ParseMediaType(res.Header().Get("Content-Disposition"))
			if res.Code != http.StatusOK || err != nil || kind != "attachment" || params["filename"] != "測試."+format {
				t.Fatalf("download: status %d, headers %v", res.Code, res.Header())
			}
			if format == "csv" {
				if !strings.Contains(res.Body.String(), ",0017,,,Sample Student,") {
					t.Fatalf("CSV is missing the student: %s", res.Body)
				}
			} else {
				book, err := excelize.OpenReader(res.Body)
				if err != nil {
					t.Fatal(err)
				}
				defer book.Close()
				if id, err := book.GetCellValue("Grades", "E2"); err != nil || id != "0017" {
					t.Fatalf("Excel student ID = %q, %v", id, err)
				}
			}
			res = httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			if res.Code != http.StatusNotFound {
				t.Fatalf("reused ticket: status %d", res.Code)
			}
		})
	}
}
