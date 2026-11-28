// Package viewer serves a local review page that shows a graded submission's
// files beside the agent's per-question comments and lets the instructor
// adjust question scores.
package viewer

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
)

//go:embed page.html
var page []byte

//go:embed page.js
var script []byte

//go:embed annotations.js
var annotationScript []byte

// Student is one graded identity shown in the viewer. Group hand-ins list
// each member separately because members can receive different scores.
type Student struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Submission int            `json:"submission"` // Batch position, or -1 for a roster-only student.
	Evidence   string         `json:"evidence,omitempty"`
	Feedback   string         `json:"feedback"`
	Grades     []grader.Grade `json:"grades"`
}

// Session describes what the page shows. Save persists a score change and is
// called from the HTTP handler goroutine.
type Session struct {
	Title           string
	Homework        grader.Homework
	Students        []Student
	Files           []string
	Submissions     [][]string // Files grouped by hand-in, in TUI queue order.
	Live            Live
	Save            func(ctx context.Context, studentID string, index int, score float64) error
	SaveAnnotations func(context.Context, string, int, grader.PDFAnnotations) error
}

// Edit reports a score saved from the browser.
type Edit struct {
	StudentID string
	Index     int
	Score     float64
}

// Server is a running viewer. Close stops it.
type Server struct {
	URL   string
	Edits <-chan Edit

	srv          *http.Server
	edits        chan Edit
	ctx          context.Context
	cancel       context.CancelFunc
	pages        *pageRenderer
	mu           sync.Mutex
	sess         Session
	files        []file
	changed      chan struct{}
	revision     uint64 // Changes to saved grades or students.
	pendingEdits []Edit
	host         string
	token        string
}

type file struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	URL        string `json:"url"`
	Key        string `json:"key"` // The upload label used in the grading evidence.
	Submission int    `json:"submission"`
	path       string
	entry      int // Index inside an archive, or -1 for a plain file.
	member     string
}

// Start listens on a random loopback port. The URL embeds a random token so
// other local users and web pages cannot read the submission or edit grades.
func Start(ctx context.Context, sess Session) (*Server, error) {
	if sess.Save == nil {
		return nil, errors.New("viewer needs a save function")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		ln.Close()
		return nil, err
	}
	pages, err := newPageRenderer()
	if err != nil {
		ln.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &Server{pages: pages, sess: sess, ctx: ctx, cancel: cancel, edits: make(chan Edit, 32), changed: make(chan struct{}), revision: 1, host: ln.Addr().String(), token: hex.EncodeToString(secret)}
	s.Edits = s.edits
	s.URL = "http://" + s.host + "/" + s.token + "/"
	uploads := sess.Submissions
	if uploads == nil {
		uploads = [][]string{sess.Files}
	}
	for i, paths := range uploads {
		for _, f := range listFiles(paths) {
			f.Submission = i
			f.URL = "/" + s.token + "/files/" + strconv.Itoa(len(s.files))
			s.files = append(s.files, f)
		}
	}
	s.srv = &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go s.srv.Serve(ln)
	go s.forwardEdits()
	context.AfterFunc(ctx, func() {
		s.srv.Close()
		s.pages.close()
	})
	return s, nil
}

// Close stops the server and wakes clients waiting for changes.
func (s *Server) Close() {
	s.cancel()
	s.srv.Close()
}

func (s *Server) Done() <-chan struct{} { return s.ctx.Done() }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Reject DNS rebinding and requests without the session token.
	if r.Host != s.host {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	token, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if subtle.ConstantTimeCompare([]byte(token), []byte(s.token)) != 1 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch {
	case rest == "" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; frame-src 'self'; img-src 'self' data:; object-src 'self'")
		w.Write(page)
	case rest == "page.js" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(script)
	case rest == "annotations.js" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(annotationScript)
	case rest == "pdf-lib.min.js" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, input.PDFLib)
	case rest == "api/session" && r.Method == http.MethodGet:
		s.writeSession(w)
	case rest == "api/events" && r.Method == http.MethodGet:
		s.serveEvents(w, r)
	case rest == "api/score" && r.Method == http.MethodPost:
		s.saveScore(w, r)
	case rest == "api/annotation" && r.Method == http.MethodPost:
		s.saveAnnotation(w, r)
	case strings.HasPrefix(rest, "files/") && r.Method == http.MethodGet:
		id, sub, _ := strings.Cut(strings.TrimPrefix(rest, "files/"), "/")
		n, err := strconv.Atoi(id)
		if err != nil || n < 0 || n >= len(s.files) {
			http.NotFound(w, r)
			return
		}
		switch {
		case sub == "":
			s.serveFile(w, r, n)
		case sub == "text":
			s.serveDocumentText(w, r, n)
		case sub == "pages":
			s.servePages(w, r, n, "")
		case strings.HasPrefix(sub, "pages/"):
			s.servePages(w, r, n, strings.TrimPrefix(sub, "pages/"))
		default:
			http.NotFound(w, r)
		}
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) writeSession(w http.ResponseWriter) {
	s.mu.Lock()
	data, err := json.Marshal(s.snapshot())
	s.mu.Unlock()
	if err != nil {
		http.Error(w, "invalid grading session", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
}

func (s *Server) saveScore(w http.ResponseWriter, r *http.Request) {
	// A JSON content type forces a CORS preflight for cross-origin pages.
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "expected JSON"})
		return
	}
	var req struct {
		StudentID string   `json:"studentId"`
		Index     *int     `json:"index"`
		Score     *float64 `json:"score"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil || req.Index == nil || req.Score == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "send studentId, index, and score"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i, score, questions := *req.Index, *req.Score, s.sess.Homework.Questions
	st, grade := s.editableGrade(w, req.StudentID, i)
	if grade == nil {
		return
	}
	if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > questions[i].TotalPoints {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("Q%d score must be between 0 and %g", i+1, questions[i].TotalPoints)})
		return
	}
	if err := s.sess.Save(r.Context(), req.StudentID, i, score); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	grade.Score = score
	s.finishEdit(w, st, *grade)
}

// SaveRecordScore serializes a terminal gradebook edit with browser edits.
// The terminal can also assign a score to an existing ungraded question.
func (s *Server) SaveRecordScore(ctx context.Context, studentID string, index int, score float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.sess.Students {
		st := &s.sess.Students[i]
		if st.ID != studentID {
			continue
		}
		if err := s.sess.Save(ctx, studentID, index, score); err != nil {
			return err
		}
		pos, found := slices.BinarySearchFunc(st.Grades, index, func(g grader.Grade, index int) int { return g.Index - index })
		if found {
			st.Grades[pos].Score = score
		} else {
			st.Grades = slices.Insert(st.Grades, pos, grader.Grade{Index: index, Score: score})
		}
		s.revision++
		s.notify()
		return nil
	}
	return errors.New("student unavailable")
}

func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, n int) {
	f := s.files[n]
	if ct := contentType(f.Name); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	// RFC 2231 encoding keeps non-ASCII student filenames valid in the header.
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": path.Base(strings.ReplaceAll(f.Name, " › ", "/"))}))
	src, err := s.pages.source(n, f)
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	data, err := os.Open(src)
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	defer data.Close()
	info, err := data.Stat()
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	http.ServeContent(w, r, "", info.ModTime(), data)
}

// serveDocumentText shows office documents as extracted plain text.
func (s *Server) serveDocumentText(w http.ResponseWriter, r *http.Request, n int) {
	f := s.files[n]
	if f.Kind != "document" {
		http.NotFound(w, r)
		return
	}
	src, err := s.pages.source(n, f)
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	data, err := os.ReadFile(src)
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	text, err := input.DocumentText(r.Context(), f.Name, data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, text)
}

// Use the same archive member names the grading agent cites in its annotations.
func listFiles(paths []string) []file {
	var files []file
	labels := grader.UploadLabels(paths)
	for idx, p := range paths {
		label := labels[idx]
		var members []file
		add := func(i int, name string) {
			members = append(members, file{Name: label + " › " + name, Key: label + "/" + name, Kind: kind(name), path: p, entry: i, member: name})
		}
		switch {
		case strings.EqualFold(filepath.Ext(p), ".zip"):
			if z, err := zip.OpenReader(p); err == nil {
				for i, entry := range z.File {
					if entry.Mode().IsRegular() && !input.IgnoreArchiveEntry(entry.Name) {
						add(i, entry.Name)
					}
				}
				z.Close()
				files = append(files, members...)
				continue
			}
		case input.IsTar(p):
			if src, err := os.Open(p); err == nil {
				_, err = input.WalkTar(p, src, input.MaxArchiveEntries, func(i int, name string, _ io.Reader) error { add(i, name); return nil })
				src.Close()
				if err == nil {
					files = append(files, members...)
					continue
				}
			}
		}
		files = append(files, file{Name: label, Key: label, Kind: kind(p), path: p, entry: -1})
	}
	return files
}

func kind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		return "pdf"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return "image"
	case ".docx", ".docm", ".dotx", ".pptx", ".pptm", ".ppsx", ".xlsx", ".xlsm", ".odt", ".odp", ".ods", ".doc", ".rtf":
		return "document"
	case ".txt", ".md", ".py", ".js", ".ts", ".sol", ".go", ".java", ".c", ".cpp", ".h", ".csv", ".json", ".yaml", ".yml", ".html", ".css", ".ipynb", ".r", ".sql", ".sh":
		return "text"
	}
	return "other"
}

// contentType keeps student HTML and scripts inert by serving them as text.
func contentType(name string) string {
	switch kind(name) {
	case "pdf":
		return "application/pdf"
	case "image":
		return mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	case "text":
		return "text/plain; charset=utf-8"
	}
	return "application/octet-stream"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// OpenBrowser opens url with the platform's default handler.
func OpenBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
