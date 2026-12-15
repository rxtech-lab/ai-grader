package web

import (
	"crypto/rand"
	"log"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/sirily11/ai-grader/internal/export"
)

type reportDownload struct {
	book     export.Workbook
	filename string
	format   string
	mimeType string
}

func (s *Server) prepareDownload(r *http.Request, in struct {
	Plan   export.Plan `json:"plan"`
	Name   string      `json:"name"`
	Format string      `json:"format"`
	// Sheet selects one worksheet by index, such as for a CSV of a workbook.
	Sheet *int `json:"sheet"`
}) (any, error) {
	var mimeType string
	switch in.Format {
	case "csv":
		mimeType = "text/csv; charset=utf-8"
	case "xlsx":
		mimeType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	default:
		return nil, httpError(http.StatusBadRequest, "choose CSV or Excel")
	}
	book, err := s.db.BuildExport(r.Context(), in.Plan)
	if err != nil {
		return nil, err
	}
	if in.Sheet != nil {
		if *in.Sheet < 0 || *in.Sheet >= len(book) {
			return nil, httpError(http.StatusBadRequest, "choose a sheet in this export")
		}
		book = book[*in.Sheet : *in.Sheet+1]
	}
	if in.Format == "csv" && len(book) > 1 {
		return nil, httpError(http.StatusBadRequest, "CSV holds one sheet; choose Excel or a single sheet")
	}
	name := path.Base(strings.ReplaceAll(in.Name, "\\", "/"))
	name = strings.Trim(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name), ". ")
	if name == "" || name == "/" {
		name = "custom_export"
	}
	runes := []rune(name)
	if len(runes) > 160 {
		name = string(runes[:160])
	}
	token := rand.Text()
	s.downloads.Store(token, reportDownload{book: book, filename: name + "." + in.Format, format: in.Format, mimeType: mimeType})
	time.AfterFunc(time.Minute, func() { s.downloads.Delete(token) })
	return map[string]string{"url": "/api/export/downloads/" + token}, nil
}

func (s *Server) downloadReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	value, ok := s.downloads.LoadAndDelete(r.PathValue("token"))
	if !ok {
		writeError(w, http.StatusNotFound, httpError(http.StatusNotFound, "this download link has expired"))
		return
	}
	download := value.(reportDownload)
	w.Header().Set("Content-Type", download.mimeType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": download.filename}))
	if err := export.StreamReport(w, download.format, download.book); err != nil {
		log.Printf("stream export: %v", err)
		panic(http.ErrAbortHandler)
	}
}
