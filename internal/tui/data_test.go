package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/storage"
)

func seedOfferingGrades(t *testing.T, m *model, term roster.Term, score float64) (roster.Summary, grader.Homework) {
	t.Helper()
	student := grader.Student{ID: "0042", Name: "Ada Test", FirstName: "Ada", LastName: "Test", Email: "ada@example.test"}
	class, err := m.db.CreateCourseClass(m.ctx, roster.Summary{CourseNumber: "MSBD5016", Term: term, Year: 2027, Name: "MSBD5016"}, []grader.Student{student})
	if err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "hw2", Title: "HW2", TotalPoints: 20, Questions: []grader.Question{{Title: "Question", TotalPoints: 20}}}
	hw, err = m.db.HomeworkForClass(m.ctx, hw, class.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.db.PrepareBatch(m.ctx, storage.Batch{Homework: hw, ClassID: class.ID, Submissions: []grader.Submission{{Student: student}}, Matches: map[string]int{student.ID: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := m.db.Save(m.ctx, hw, student, grader.Result{Grades: []grader.Grade{{Index: 0, Score: score, Feedback: "Reviewed."}}}); err != nil {
		t.Fatal(err)
	}
	return class, hw
}

func TestCourseOfferingViewsAndExport(t *testing.T) {
	m, _ := fixture(t)
	seedOfferingGrades(t, m, roster.Fall, 12)
	seedOfferingGrades(t, m, roster.Spring, 17)
	choose(t, m, "View")
	finishOps(t, m, letter(m, "c"))
	choose(t, m, "2027")
	choose(t, m, "Fall")
	choose(t, m, "2027 Fall MSBD5016")
	if view := m.View(); !strings.Contains(view, "12.00/20") || strings.Contains(view, "17.00/20") {
		t.Fatal(view)
	}
	for range 4 {
		key(m, tea.KeyEsc)
	}
	finishOps(t, m, letter(m, "s"))
	letter(m, "/")
	letter(m, "ada@example.test")
	key(m, tea.KeyEnter)
	choose(t, m, "Ada Test")
	if view := m.View(); !strings.Contains(view, "Fall MSBD5016") || !strings.Contains(view, "Spring MSBD5016") {
		t.Fatal(view)
	}
	choose(t, m, "2027 Spring")
	if m.page != questions || !strings.Contains(m.View(), "17/20") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	if m.page != studentHistory {
		t.Fatal(m.View())
	}
	m.reset()
	choose(t, m, "Export")
	finishOps(t, m, letter(m, "c"))
	choose(t, m, "2027")
	choose(t, m, "Fall")
	choose(t, m, "2027 Fall MSBD5016")
	choose(t, m, "CSV")
	key(m, tea.KeyEnter)
	path := filepath.Join(t.TempDir(), "fall.csv")
	m.field.SetValue(path)
	finishOps(t, m, key(m, tea.KeyEnter))
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "Fall,2027,0042,Ada,Test,Ada Test,ada@example.test,hw2,HW2,12,20") || strings.Contains(string(data), "Spring") {
		t.Fatalf("unexpected export %q: %v", data, err)
	}
}

type exportChatFixture struct {
	*fixtureProvider
	requests []agent.ExportRequest
	reply    agent.ExportReply
}

func (p *exportChatFixture) PlanExport(_ context.Context, req agent.ExportRequest) (agent.ExportReply, error) {
	p.requests = append(p.requests, req)
	return p.reply, nil
}

func TestRefineAndSaveVirtualExport(t *testing.T) {
	m, graderProvider := fixture(t)
	class, hw := seedOfferingGrades(t, m, roster.Fall, 12)
	seedOfferingGrades(t, m, roster.Spring, 17)
	provider := &exportChatFixture{fixtureProvider: graderProvider}
	m.provider = provider
	choose(t, m, "Export")
	letter(m, "a")
	request := func(text string, reply agent.ExportReply) {
		t.Helper()
		provider.reply = reply
		m.chat.editor.SetValue(text)
		finishOps(t, m, key(m, tea.KeyEnter))
		if m.message != "" || m.page != exportChat {
			t.Fatal(m.View())
		}
	}
	request("I want 2027 Fall MSBD5016 grades.", agent.ExportReply{Message: "Fall grades selected.", Plan: &export.Plan{ClassIDs: []int64{class.ID}}})
	plan := &export.Plan{ClassIDs: []int64{class.ID}, Normalize: []export.Normalization{{HomeworkID: hw.GradebookID(), Max: 10}}}
	request("Normalize HW2 to max 10.", agent.ExportReply{Message: "HW2 will be scored out of 10.", Plan: plan})
	if req := provider.requests[1]; len(req.Messages) != 3 || len(req.Draft.ClassIDs) != 1 || req.Draft.ClassIDs[0] != class.ID || len(req.Catalog) != 2 {
		t.Fatalf("refinement lost its export context: %+v", req)
	}
	request("I might want a different course.", agent.ExportReply{Message: "Which course?"})
	if m.chat.draft != plan || !strings.Contains(m.View(), "Which course?") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyCtrlS)
	m.field.SetValue("Fall normalized")
	finishOps(t, m, key(m, tea.KeyEnter))
	key(m, tea.KeyEnter) // Dismiss the save notice.
	m.reset()
	choose(t, m, "Export")
	letter(m, "a")
	finishOps(t, m, key(m, tea.KeyCtrlO))
	choose(t, m, "Fall normalized")
	key(m, tea.KeyCtrlE)
	choose(t, m, "CSV")
	if view := m.View(); !strings.Contains(view, "6.00/10 virtual") {
		t.Fatal(view)
	}
	key(m, tea.KeyEnter)
	path := filepath.Join(t.TempDir(), "normalized.csv")
	m.field.SetValue(path)
	finishOps(t, m, key(m, tea.KeyEnter))
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), ",HW2,6,10,Graded,Normalized") {
		t.Fatalf("unexpected virtual export %q: %v", data, err)
	}
	stored, err := m.db.Records(m.ctx, hw.GradebookID())
	if err != nil || len(stored) != 1 || stored[0].Grades[0].Score != 12 {
		t.Fatalf("virtual export changed recorded grades: %+v, %v", stored, err)
	}
}
