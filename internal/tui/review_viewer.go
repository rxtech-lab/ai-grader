package tui

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/viewer"
)

// A browser session stays open while navigating within a batch or a gradebook.
type reviewViewer struct {
	server      *viewer.Server
	note        string
	interrupted string
	reason      string
}

type viewerEditMsg struct {
	server *viewer.Server
	edit   viewer.Edit
}

func waitViewerEdit(s *viewer.Server) tea.Cmd {
	return func() tea.Msg {
		edit, ok := <-s.Edits
		if !ok {
			return nil
		}
		return viewerEditMsg{s, edit}
	}
}

func (p screen) batchReview() bool { return p == ready || p == review || p == finished }

func (p screen) savedGradeReview() bool {
	switch p {
	case students, questions, detail, overallFeedback, editScore, confirmScore, savedSubmissionPath:
		return true
	}
	return false
}

func (m *model) canOpenSavedGradesViewer() bool {
	return m.page.savedGradeReview() && !m.isForm() && m.page != confirmScore &&
		!m.history.openedGrade && !m.editingSearch && len(m.records) > 0
}

func viewerStudent(pos int, r grader.Record) viewer.Student {
	return viewer.Student{ID: r.Student.ID, Name: studentLabel(r.Student), Submission: pos,
		Evidence: r.MemberEvidence, Feedback: r.Feedback, Grades: slices.Clone(r.Grades)}
}

func (m *model) viewerStudents() []viewer.Student {
	var students []viewer.Student
	seen := map[string]bool{}
	matched := map[int]bool{}
	byID := map[string]grader.Record{}
	groups := map[string][]grader.Record{}
	for _, r := range m.records {
		byID[r.Student.ID] = r
		if r.GroupKey != "" {
			groups[r.GroupKey] = append(groups[r.GroupKey], r)
		}
	}
	add := func(pos int, r grader.Record) {
		students = append(students, viewerStudent(pos, r))
		seen[r.Student.ID] = true
		if index, ok := m.class.Matches[r.Student.ID]; ok {
			matched[index] = true
		}
	}
	for i, sub := range m.queue {
		if m.hw.GroupWork {
			members := groups[sub.GroupKey()]
			if len(members) == 0 {
				students = append(students, viewer.Student{ID: fmt.Sprintf("\x1egroup/%d", i), Name: filepath.Base(sub.Path), Submission: i})
			}
			for _, r := range members {
				add(i, r)
			}
			continue
		}
		r, ok := byID[sub.Student.ID]
		if !ok {
			r.Student = sub.Student
		}
		add(i, r)
	}
	for _, r := range m.records {
		if !seen[r.Student.ID] {
			add(-1, r)
		}
	}
	for i, member := range m.class.Members {
		if !matched[i] && !seen[member.ID] {
			students = append(students, viewer.Student{ID: fmt.Sprintf("\x1eroster/%d", i), Name: studentLabel(member), Submission: -1})
		}
	}
	return students
}

func (m *model) viewerLive() viewer.Live {
	live := viewer.Live{Submission: min(m.current, len(m.queue)-1), Phase: "ready", Drawings: maps.Clone(m.liveDrawings), Question: m.liveQuestion}
	switch {
	case m.isGrading():
		live.Phase = "grading"
		if m.busy == cancelGradingLabel {
			live.Phase = "canceling"
		}
	case m.viewer.interrupted != "":
		live.Phase, live.Detail = m.viewer.interrupted, m.viewer.reason
	case m.page == review:
		live.Phase = "review"
	case m.page == finished:
		live.Phase = "finished"
	}
	for i := range m.hw.Questions {
		if g, ok := m.liveGrades[i]; ok {
			live.Grades = append(live.Grades, g)
		}
	}
	for _, e := range m.gradingLog {
		line := viewer.Line{Kind: "status", Text: e.text}
		switch e.kind {
		case agent.EventReasoning:
			line.Kind = "summary"
		case agent.EventMessage:
			line.Kind = "message"
		case agent.EventAnnotation:
			line.Kind = "mark"
		case agent.EventGrade:
			i, _ := strconv.Atoi(e.text)
			if i < 0 || i >= len(m.hw.Questions) {
				continue
			}
			q, g := m.hw.Questions[i], m.liveGrades[i]
			line.Kind, line.Text = "grade", fmt.Sprintf("Q%d · %s · %g/%g", i+1, q.Title, g.Score, q.TotalPoints)
			if g.Score < q.TotalPoints {
				line.Kind = "deduction"
				line.Text += " · " + g.LossLabel(q.TotalPoints) + "\n" + g.LossComment(q.TotalPoints)
			}
		}
		live.Log = append(live.Log, line)
	}
	return live
}

func (m *model) publishViewer(refreshRoster bool) {
	if s := m.viewer.server; s != nil {
		var students []viewer.Student
		if refreshRoster {
			students = m.viewerStudents()
		}
		s.Publish(m.viewerLive(), students)
	}
}

func (m *model) savedGradeSelection() viewer.Live {
	index := m.studentIndex
	if m.page == students {
		index = -1
		if rows := m.filteredStudents(); m.cursor < len(rows) {
			index = rows[m.cursor]
		}
	}
	return viewer.Live{Phase: "saved", Submission: index}
}

func (m *model) publishSavedGradeSelection() {
	if m.viewer.server != nil {
		m.viewer.server.Publish(m.savedGradeSelection(), nil)
	}
}

func (m *model) openReviewViewer() tea.Cmd {
	var wait tea.Cmd
	if m.viewer.server == nil {
		db, hw := m.db, m.hw
		session := viewer.Session{
			Title: hw.GradebookTitle(), Homework: hw,
			Save: func(ctx context.Context, studentID string, index int, score float64) error {
				return db.UpdateScoreForHomework(ctx, hw, studentID, index, score)
			},
			SaveAnnotations: func(ctx context.Context, id string, i int, a grader.PDFAnnotations) error {
				return db.UpdateAnnotationsForHomework(ctx, hw, id, i, a)
			},
		}
		if m.page.savedGradeReview() {
			session.Live = m.savedGradeSelection()
			session.Submissions = make([][]string, len(m.records))
			for i, record := range m.records {
				session.Students = append(session.Students, viewerStudent(i, record))
				session.Submissions[i] = m.savedGradeFiles[record.Student.ID]
				// Saved group grades retain the absolute path to the shared upload.
				if p := record.GroupKey; filepath.IsAbs(p) {
					if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
						session.Submissions[i] = []string{p}
					}
				}
			}
		} else {
			session.Students, session.Live = m.viewerStudents(), m.viewerLive()
			session.Submissions = make([][]string, len(m.queue))
			for i, sub := range m.queue {
				session.Submissions[i] = sub.Files()
			}
		}
		server, err := viewer.Start(m.ctx, session)
		if err != nil {
			m.viewer.note = "Could not open the grading page: " + err.Error()
			return nil
		}
		m.viewer.server, wait = server, waitViewerEdit(server)
	} else if m.page.savedGradeReview() {
		m.publishSavedGradeSelection()
	}
	url := m.viewer.server.URL
	m.viewer.note = "Review page open at " + url
	if err := m.openBrowser(url); err != nil {
		m.viewer.note = "Open " + url + " in your browser"
	}
	return wait
}

func (m *model) closeViewer() {
	if m.viewer.server != nil {
		m.viewer.server.Close()
	}
	m.viewer = reviewViewer{}
}

// applyViewerEdit mirrors a browser score change in the review and gradebook.
func (m *model) applyViewerEdit(e viewer.Edit) {
	g, ok := m.viewer.server.SavedGrade(e.StudentID, e.Index)
	if !ok {
		return
	}
	scoreChanged := false
	set := func(grades []grader.Grade) {
		for i := range grades {
			if grades[i].Index == e.Index {
				scoreChanged = scoreChanged || grades[i].Score != g.Score
				grades[i] = g
			}
		}
	}
	if m.page.batchReview() && !m.hw.GroupWork && m.current < len(m.queue) && m.queue[m.current].Student.ID == e.StudentID {
		set(m.result.Grades)
	}
	if m.page.batchReview() {
		for i := range m.result.Members {
			if m.result.Members[i].Student.ID == e.StudentID {
				set(m.result.Members[i].Grades)
			}
		}
	}
	name := ""
	for i := range m.records {
		if m.records[i].Student.ID == e.StudentID {
			set(m.records[i].Grades)
			name = studentLabel(m.records[i].Student) + " · "
		}
	}
	total := 0.0
	if e.Index >= 0 && e.Index < len(m.hw.Questions) {
		total = m.hw.Questions[e.Index].TotalPoints
	}
	if scoreChanged {
		m.viewer.note = fmt.Sprintf("%sQ%d changed to %g/%g in the browser", name, e.Index+1, g.Score, total)
	} else {
		m.viewer.note = fmt.Sprintf("%sQ%d annotation updated in the browser", name, e.Index+1)
	}
}
