package tui

import (
	"context"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/xuri/excelize/v2"
)

// Deliver consecutive storage/provider completions. Focus and blink commands
// can be left to Bubble Tea once the screen is awaiting input.
func finishOps(t *testing.T, m *model, cmd tea.Cmd) {
	t.Helper()
	for m.busy != "" {
		if cmd == nil {
			t.Fatalf("no command for %s", m.busy)
		}
		_, cmd = m.Update(cmd())
	}
}

func choose(t *testing.T, m *model, prefix string) {
	t.Helper()
	key(m, tea.KeyHome)
	for _, item := range m.items() {
		if strings.HasPrefix(item, prefix) {
			finishOps(t, m, key(m, tea.KeyEnter))
			return
		}
		key(m, tea.KeyDown)
	}
	t.Fatalf("missing %q in %s", prefix, m.View())
}

func putFile(t *testing.T, dir, name, contents string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSpecFileDropdownAndEditor(t *testing.T) {
	m, _ := fixture(t)
	dir := t.TempDir()
	const original = "# rubric comment\r\nid: quiz\r\ntitle: Arithmetic\r\ndescription: ''\r\ntotalPoints: 10\r\nquestions: [{title: Q, description: '', answer: '4', totalPoints: 10}]\r\n"
	putFile(t, dir, "quiz-a.yaml", original)
	path := putFile(t, dir, "quiz-b.yml", original)
	putFile(t, dir, "quiz-other.txt", "")

	choose(t, m, "Homework specs")
	letter(m, "o")
	letter(m, filepath.Join(dir, "quiz-"))
	if view := m.View(); !strings.Contains(view, "quiz-a.yaml") || !strings.Contains(view, "quiz-b.yml") || strings.Contains(view, "quiz-other.txt") {
		t.Fatal(view)
	}
	key(m, tea.KeyDown)
	key(m, tea.KeyDown)
	key(m, tea.KeyTab)
	if m.field.Value() != path {
		t.Fatalf("completed to %q", m.field.Value())
	}
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != specView || !strings.Contains(m.View(), "Answer key   4") || strings.Contains(m.View(), "totalPoints:") {
		t.Fatal(m.View())
	}
	letter(m, "e")
	choose(t, m, "Points")
	m.field.SetValue("-1")
	key(m, tea.KeyEnter)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != original || m.page != specValue || m.message == "" || m.field.Value() != "-1" {
		t.Fatalf("invalid edit lost the source or draft: %s, %v", m.View(), err)
	}
	key(m, tea.KeyEnter)
	key(m, tea.KeyEsc)
	choose(t, m, "Title")
	key(m, tea.KeyCtrlU)
	letter(m, "Algebra")
	key(m, tea.KeyEnter)
	finishOps(t, m, key(m, tea.KeyCtrlS))
	data, err = os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "title: Algebra\r\n") || !strings.Contains(string(data), "# rubric comment") || m.hw.Title != "Algebra" {
		t.Fatalf("not saved: %s %v", data, err)
	}
	key(m, tea.KeyEnter)
	letter(m, "e")
	choose(t, m, "Title")
	letter(m, "unsaved")
	key(m, tea.KeyEnter)
	key(m, tea.KeyEsc)
	letter(m, "y")
	if m.page != specView || strings.Contains(m.View(), "unsaved") {
		t.Fatal(m.View())
	}
}

func TestStoredSpecEditProtectsGradesAndPreparesAddedQuestions(t *testing.T) {
	m, _ := fixture(t)
	if err := m.db.UpdateScore(m.ctx, m.hw.ID, "1", 0, 6); err != nil {
		t.Fatal(err)
	}
	choose(t, m, "View")
	choose(t, m, "Homework")
	letter(m, "s")
	letter(m, "e")
	choose(t, m, "Questions")
	choose(t, m, "1. Question")
	choose(t, m, "Title")
	m.editor.SetValue("Different")
	key(m, tea.KeyCtrlS)
	finishOps(t, m, key(m, tea.KeyCtrlS))
	if m.page != specConflict || !strings.Contains(m.View(), "Q1 has saved grading data") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	if m.page != specQuestion || m.rubric.question().Title != "Different" {
		t.Fatal("canceling the save did not return to the edited question")
	}
	choose(t, m, "Title")
	m.editor.SetValue("Question")
	key(m, tea.KeyCtrlS)
	key(m, tea.KeyEsc)
	choose(t, m, "Add question")
	letter(m, "Added")
	key(m, tea.KeyEnter)
	choose(t, m, "Points")
	m.field.SetValue("2")
	key(m, tea.KeyEnter)
	key(m, tea.KeyEsc)
	key(m, tea.KeyEsc)
	choose(t, m, "Title")
	m.field.SetValue("Revised")
	key(m, tea.KeyEnter)
	finishOps(t, m, key(m, tea.KeyCtrlS))
	key(m, tea.KeyEnter)
	finishOps(t, m, key(m, tea.KeyEsc))
	if m.page != students || m.hw.Title != "Revised" || m.records[0].Complete || m.records[0].Grades[0].Score != 6 {
		t.Fatal(m.View())
	}
	if err := m.db.UpdateScore(m.ctx, m.hw.ID, "2", 1, 2); err != nil {
		t.Fatalf("added question unavailable for an existing student: %v", err)
	}
	m.reset()
	choose(t, m, "Grade")
	choose(t, m, "Revised")
	if m.page != specView || m.hw.Questions[1].Title != "Added" {
		t.Fatal(m.View())
	}
	letter(m, "e")
	choose(t, m, "Questions")
	choose(t, m, "1. Question")
	choose(t, m, "Description")
	m.editor.SetValue("Use the revised criteria.")
	key(m, tea.KeyCtrlS)
	finishOps(t, m, key(m, tea.KeyCtrlS))
	choose(t, m, "Save as new homework")
	if m.page != specCopy {
		t.Fatal(m.View())
	}
	m.field.SetValue("hw-revised")
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != specView || m.hw.GradebookID() != "hw-revised" || m.hw.ClassID != 0 || m.hw.Questions[0].Description != "Use the revised criteria." {
		t.Fatal(m.View())
	}
	copyRecords, err := m.db.Records(m.ctx, m.hw.GradebookID())
	if err != nil || len(copyRecords) != 0 {
		t.Fatalf("copied homework should start without grades: %+v, %v", copyRecords, err)
	}
}

func TestCreateRubricWithQuestionOptionAndSubquestionForms(t *testing.T) {
	m, _ := fixture(t)
	offering, err := m.db.CreateCourseClass(m.ctx, roster.Summary{
		CourseNumber: "MSBD5017", Term: roster.Fall, Year: 2027,
	}, []grader.Student{{ID: "1", Name: "Alex"}})
	if err != nil {
		t.Fatal(err)
	}
	choose(t, m, "Homework specs")
	choose(t, m, "New homework spec")
	set := func(label, value string) {
		t.Helper()
		choose(t, m, label)
		switch m.page {
		case specValue:
			m.field.SetValue(value)
			key(m, tea.KeyEnter)
		case specParagraph:
			m.editor.SetValue(value)
			key(m, tea.KeyCtrlS)
		default:
			t.Fatalf("expected a field form for %s: %s", label, m.View())
		}
	}
	set("Title", "New quiz")
	set("Homework ID", "hw") // The class-scoped rubric may reuse a legacy ID.
	set("Description", "Explain the reasoning.\nShow your work.")
	choose(t, m, "Questions")
	set("Add question", "Colors")
	set("Points", "8")
	set("Answer key", "Blue")
	choose(t, m, "Options")
	set("Add option", "Red")
	set("Add option", "Green")
	set("Add option", "Blue")
	key(m, tea.KeyHome)
	key(m, tea.KeyDown)
	letter(m, "d")
	letter(m, "y")
	key(m, tea.KeyEsc)
	choose(t, m, "Subquestions")
	set("Add question", "Explain")
	set("Points", "3")
	set("Description", "Give an example")
	key(m, tea.KeyEsc)
	set("Add question", "Temporary")
	choose(t, m, "Delete question")
	letter(m, "y")
	key(m, tea.KeyEsc)
	key(m, tea.KeyEsc)
	set("Add question", "First")
	key(m, tea.KeyEsc)
	letter(m, "[")
	key(m, tea.KeyEsc)
	finishOps(t, m, key(m, tea.KeyCtrlS))
	if m.page != classes {
		t.Fatal(m.View())
	}
	choose(t, m, offering.Label())
	key(m, tea.KeyEnter)
	if m.page != specView || m.hw.ClassID != offering.ID || len(m.hw.Questions) != 2 || m.hw.Questions[0].Title != "First" {
		t.Fatal(m.View())
	}
	q := m.hw.Questions[1]
	if !slices.Equal(q.Options, []string{"Red", "Blue"}) || q.Answer != "Blue" || q.TotalPoints != 8 || len(q.Questions) != 1 || q.Questions[0].Description != "Give an example" {
		t.Fatalf("lost structured edits: %+v", q)
	}
	saved, err := m.db.Homeworks(m.ctx)
	if err != nil || len(saved) != 2 || saved[0].Title != "Homework" || saved[0].GradebookID() != "hw" ||
		saved[1].ID != "hw" || saved[1].GradebookID() == "hw" || saved[1].ClassID != offering.ID ||
		saved[1].CourseNumber != "MSBD5017" || saved[1].Term != "Fall" || saved[1].Year != 2027 {
		t.Fatalf("saved specs %v, %v", saved, err)
	}
	m.reset()
	choose(t, m, "Grade")
	choose(t, m, "New quiz")
	if m.page != specView || m.hw.GradebookID() != saved[1].GradebookID() || m.spec.Path != "" {
		t.Fatal(m.View())
	}
}

type namingProvider struct {
	*fixtureProvider
	request agent.ClassNameRequest
	err     error
}

func (p *namingProvider) SuggestClassName(_ context.Context, r agent.ClassNameRequest) (string, error) {
	p.request = r
	return "Algebra A", p.err
}

func TestRosterImportGradingAndExports(t *testing.T) {
	m, p := fixture(t)
	namer := &namingProvider{fixtureProvider: p}
	m.provider = namer
	dir := t.TempDir()
	const classLabel = "2026 Fall MSBD5017 · Algebra A"
	rosterPath := putFile(t, dir, "algebra.csv", "Student ID,Name,First Name,Last Name,Email,Class\n"+
		"0042,\"Cheung, Ada\",Ada,Cheung,ada@example.test,Algebra\n"+
		"0099,\"Chan, Sam\",Sam,Chan,sam@example.test,Algebra\n"+
		"0007,Missing Student,Missing,Student,missing@example.test,Algebra\n")
	choose(t, m, "Classes")
	choose(t, m, "Import class CSV")
	letter(m, strings.TrimSuffix(rosterPath, ".csv"))
	if !strings.Contains(m.View(), "algebra.csv") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyDown)
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != className || m.field.Value() != "Algebra A" || namer.request.Filename != "algebra.csv" || namer.request.ClassHint != "Algebra" {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	if m.page != classNumber {
		t.Fatal(m.View())
	}
	letter(m, "MSBD5017")
	key(m, tea.KeyEnter)
	choose(t, m, "Fall")
	if m.page != classYear {
		t.Fatal(m.View())
	}
	letter(m, "2026")
	finishOps(t, m, key(m, tea.KeyEnter))
	key(m, tea.KeyEnter)
	if m.page != classMembers || !strings.Contains(m.View(), classLabel) || !strings.Contains(m.View(), "Missing Student") {
		t.Fatal(m.View())
	}
	if member := m.chosenClass.Members[0]; member.FirstName != "Ada" || member.LastName != "Cheung" || member.Email != "ada@example.test" {
		t.Fatalf("imported profile %+v", member)
	}
	m.reset()
	putFile(t, ".", "quiz.json", `{"id":"quiz","title":"Quiz","description":"","courseNumber":"MSBD5017","term":"Fall","year":2026,"questions":[{"title":"Q","description":"","totalPoints":10}],"totalPoints":10}`)
	putFile(t, dir, "nickname_0042.txt", "answer")
	putFile(t, dir, "nickname_0042_appendix.txt", "second answer")
	putFile(t, dir, "sam-login_099.txt", "answer")
	choose(t, m, "Grade")
	choose(t, m, "Quiz")
	finishOps(t, m, key(m, tea.KeyEnter))
	choose(t, m, classLabel)
	letter(m, filepath.Join(dir, "*.txt"))
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != matchStudent || !strings.Contains(m.View(), "sam-login") || strings.Contains(m.View(), "Cheung, Ada") {
		t.Fatal(m.View())
	}
	choose(t, m, "Chan, Sam")
	if m.page != ready || len(m.queue) != 2 || len(m.queue[0].Files()) != 2 || !strings.Contains(m.View(), "nickname_0042_appendix.txt") || m.queue[0].Student.Name != "Cheung, Ada" || m.queue[1].Student != (grader.Student{ID: "099", Name: "Chan, Sam"}) {
		t.Fatalf("%s, queue %+v", m.View(), m.queue)
	}
	work := key(m, tea.KeyEnter)().(tea.BatchMsg)
	m.Update(work[0]())
	key(m, tea.KeyEnter)
	letter(m, "n")
	key(m, tea.KeyEnter)

	for _, ext := range []string{"csv", "xlsx"} {
		choose(t, m, "Export")
		choose(t, m, "Quiz")
		if !strings.Contains(m.View(), "Graded students (1)") {
			t.Fatal(m.View())
		}
		choose(t, m, "All students (3)")
		if ext == "csv" {
			choose(t, m, "CSV")
		} else {
			choose(t, m, "Excel")
		}
		if rows := m.items(); len(rows) != 3 || !strings.Contains(rows[0], "Cheung, Ada") || !strings.Contains(rows[2], "Missing Student") {
			t.Fatal(m.View())
		}
		key(m, tea.KeyEnter)
		out := filepath.Join(dir, "out."+ext)
		key(m, tea.KeyCtrlU)
		letter(m, out)
		finishOps(t, m, key(m, tea.KeyEnter))
		key(m, tea.KeyEnter)
		var rows [][]string
		if ext == "csv" {
			file, err := os.Open(out)
			if err != nil {
				t.Fatal(err)
			}
			rows, err = csv.NewReader(file).ReadAll()
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
		} else {
			book, err := excelize.OpenFile(out)
			if err != nil {
				t.Fatal(err)
			}
			rows, err = book.GetRows("Grades")
			book.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		if len(rows) != 4 || !slices.Equal(rows[1][:3], []string{"0042", "Cheung, Ada", "6"}) || !slices.Equal(rows[2][:2], []string{"0099", "Chan, Sam"}) || rows[3][0] != "0007" {
			t.Fatalf("%s rows %v", ext, rows)
		}
	}
	choose(t, m, "Grade")
	choose(t, m, "Quiz")
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != classes || !strings.HasPrefix(m.items()[m.cursor], classLabel) {
		t.Fatalf("did not remember class: %s", m.View())
	}
}

func TestAttachClassAtExportAndReuseMatchOnAnotherHomework(t *testing.T) {
	m, _ := fixture(t)
	class, err := m.db.CreateClass(m.ctx, "Section B", []grader.Student{{ID: "01", Name: "Alexander"}, {ID: "2", Name: "Blair Lee"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.db.UpdateScore(m.ctx, m.hw.ID, "1", 0, 7); err != nil {
		t.Fatal(err)
	}
	choose(t, m, "Export")
	choose(t, m, "Homework")
	finishOps(t, m, letter(m, "c"))
	choose(t, m, "Section B")
	choose(t, m, "Alexander")
	key(m, tea.KeyEnter)
	choose(t, m, "Graded students (1)")
	choose(t, m, "CSV")
	rows := m.exportRows()
	if len(rows) != 1 || rows[0].Student != (grader.Student{ID: "01", Name: "Alexander"}) || rows[0].Grades[0].Score != 7 {
		t.Fatalf("existing gradebook %v", rows)
	}
	c, err := m.db.Class(m.ctx, class.ID, "next-homework")
	if err != nil {
		t.Fatal(err)
	}
	matches, unresolved := c.Match([]grader.Student{{ID: "1", Name: "another login"}})
	if len(unresolved) != 0 || len(matches) != 1 || matches["1"] != 0 {
		t.Fatalf("lost class alias: %v, %v", matches, unresolved)
	}
	records, err := m.db.Records(m.ctx, m.hw.ID)
	if err != nil || records[0].Student != (grader.Student{ID: "1", Name: "Alexander"}) || records[0].Grades[0].Score != 7 {
		t.Fatalf("original grade identity or score lost: %+v %v", records, err)
	}
}

func TestRosterNamingFailureAllowsManualName(t *testing.T) {
	m, p := fixture(t)
	m.provider = &namingProvider{fixtureProvider: p, err: errors.New("offline")}
	path := putFile(t, t.TempDir(), "Section_2.csv", "Student ID,Name\n01,Jo\n02,Pat\n")
	choose(t, m, "Classes")
	choose(t, m, "Import class CSV")
	letter(m, path)
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != className || !strings.Contains(m.message, "offline") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	if m.field.Value() != "Section 2" {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	letter(m, "MSBD5016")
	key(m, tea.KeyEnter)
	choose(t, m, "Spring")
	letter(m, "2027")
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != classMembers || m.chosenClass.Size != 2 {
		t.Fatal(m.View())
	}
}
