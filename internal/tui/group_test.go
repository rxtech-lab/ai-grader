package tui

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/xuri/excelize/v2"
)

type teamProvider struct{ requests []agent.Request }

func (p *teamProvider) Grade(_ context.Context, req agent.Request, progress func(string)) (grader.Result, error) {
	p.requests = append(p.requests, req)
	progress("Reading shared work")
	return grader.Result{Members: []grader.MemberResult{
		{Student: grader.Student{Name: "Ada", ID: "001"}, Evidence: "report.pdf p. 1", Grades: []grader.Grade{{Index: 0, Score: 5, Feedback: "Complete"}}, Feedback: "Documented all steps."},
		{Student: grader.Student{Name: "Blair"}, Evidence: "teams.csv row 2", Grades: []grader.Grade{{Index: 0, Score: 3, Feedback: "Partial contribution"}}, Feedback: "Contributed the outline."},
	}, Usage: grader.Usage{Model: "fixture", InputTokens: 12}}, nil
}

func TestGroupHomeworkFromSpecThroughBothExports(t *testing.T) {
	m, _ := fixture(t)
	p := new(teamProvider)
	m.provider = p
	spec := putFile(t, ".", "project.yaml", "id: project\ntitle: Team project\ndescription: Use the contribution log.\ntotalPoints: 5\nquestions: [{title: Report, description: Explain the work., totalPoints: 5}]\n")
	_, err := m.db.CreateClass(m.ctx, "Lab", []grader.Student{{Name: "Ada", ID: "001"}, {Name: "Blair"}, {Name: "Other student", ID: "003"}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	upload := putFile(t, dir, "Team Indigo.zip", "fixture provider reads the path")
	ref := putFile(t, dir, "teams.csv", "Team,Name\nIndigo,Blair\n")
	choose(t, m, "Grade")
	choose(t, m, "Team project")
	letter(m, "e")
	choose(t, m, "Group work")
	finishOps(t, m, key(m, tea.KeyCtrlS))
	key(m, tea.KeyEnter)
	source, err := os.ReadFile(spec)
	if err != nil || !strings.Contains(string(source), "groupWork: true") {
		t.Fatalf("saved spec %s, %v", source, err)
	}
	finishOps(t, m, key(m, tea.KeyEnter))
	choose(t, m, "Lab")
	if m.page != groupReferencePath {
		t.Fatal(m.View())
	}
	letter(m, ref)
	key(m, tea.KeyEnter)
	letter(m, dir)
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != ready || len(m.queue) != 1 || len(m.records) != 0 {
		t.Fatalf("reference or non-uploaders in queue: %s %+v", m.View(), m.queue)
	}
	work := letter(m, "y")().(tea.BatchMsg)
	m.Update(work[0]())
	if len(p.requests) != 1 || p.requests[0].Submission.Path != upload || p.requests[0].GroupReference != ref || len(p.requests[0].ClassMembers) != 3 || m.page != review {
		t.Fatalf("group request: %+v, %s", p.requests, m.View())
	}
	if view := m.View(); !strings.Contains(view, "Ada") || !strings.Contains(view, "Blair") || !strings.Contains(view, "3.0/5") || strings.Contains(view, "Other student") {
		t.Fatal(view)
	}
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)

	for _, ext := range []string{"csv", "xlsx"} {
		choose(t, m, "Export")
		choose(t, m, "Team project")
		choose(t, m, "Graded students (2)")
		if ext == "csv" {
			choose(t, m, "CSV")
		} else {
			choose(t, m, "Excel")
		}
		key(m, tea.KeyEnter)
		out := filepath.Join(t.TempDir(), "grades."+ext)
		m.field.SetValue(out)
		finishOps(t, m, key(m, tea.KeyEnter))
		key(m, tea.KeyEnter)
		var rows [][]string
		if ext == "csv" {
			f, err := os.Open(out)
			if err != nil {
				t.Fatal(err)
			}
			rows, err = csv.NewReader(f).ReadAll()
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		} else {
			f, err := excelize.OpenFile(out)
			if err != nil {
				t.Fatal(err)
			}
			rows, err = f.GetRows("Grades")
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		if len(rows) != 3 || !slices.Equal(rows[1][:3], []string{"001", "Ada", "5"}) || !slices.Equal(rows[2][:3], []string{"", "Blair", "3"}) {
			t.Fatalf("%s rows: %v", ext, rows)
		}
	}

	choose(t, m, "View")
	choose(t, m, "Team project")
	choose(t, m, "Blair")
	choose(t, m, "Overall feedback")
	if view := m.View(); !strings.Contains(view, "Team Indigo.zip") || !strings.Contains(view, "teams.csv row 2") {
		t.Fatal(view)
	}
	m.reset()
	choose(t, m, "Grade")
	choose(t, m, "Team project")
	finishOps(t, m, key(m, tea.KeyEnter))
	choose(t, m, "Lab")
	key(m, tea.KeyEnter) // An external reference is optional.
	letter(m, upload)
	finishOps(t, m, key(m, tea.KeyEnter))
	key(m, tea.KeyShiftTab)
	if m.page != finished || m.skipped != 1 || len(p.requests) != 1 {
		t.Fatalf("regraded a completed group: %s", m.View())
	}
}
