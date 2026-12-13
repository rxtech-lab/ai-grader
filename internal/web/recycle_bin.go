package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
)

func (s *Server) recycleBin(r *http.Request, _ none) (any, error) {
	return s.db.RecycleBin(r.Context())
}

func (s *Server) restoreRecycledItem(r *http.Request, in struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}) (any, error) {
	if err := s.db.Restore(r.Context(), in.Kind, in.ID); err != nil {
		return nil, err
	}
	if in.Kind == "enrollment" || in.Kind == "student" || in.Kind == "submission" || in.Kind == "annotation" {
		s.refreshStudentSessions(r.Context(), 0)
	}
	return nil, nil
}

func (s *Server) beginDelete(r *http.Request, in struct {
	Path string `json:"path"`
}) (any, error) {
	target, err := url.PathUnescape(in.Path)
	if err != nil || len(target) > 2048 || !strings.HasPrefix(target, "/api/") {
		return nil, errors.New("invalid deletion target")
	}
	return map[string]string{"confirmation": s.deletions.Begin(target)}, nil
}

func (s *Server) confirmDelete(r *http.Request) error {
	if !s.deletions.Consume(r.Header.Get("X-Grader-Delete-Token"), r.URL.Path) {
		return httpError(http.StatusPreconditionRequired, "confirm the deletion again before moving this item to the recycle bin")
	}
	return nil
}
