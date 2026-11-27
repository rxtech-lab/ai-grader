package tui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

func TestClassFirstHomeworkImportEditAndGrade(t *testing.T) {
	m, provider := fixture(t)
	class, _ := seedOfferingGrades(t, m, roster.Fall, 12)
	const rubric = `{"id":"hw3","title":"Research","description":"","totalPoints":10,"questions":[{"title":"Question","description":"","totalPoints":10}]}`
	spec := putFile(t, t.TempDir(), "hw3.json", rubric)
	submission := putFile(t, t.TempDir(), "Ada_0042.txt", "Evidence")
	finishOps(t, m, m.Init())
	choose(t, m, "2027 Fall MSBD5016")
	letter(m, "i")
	m.field.SetValue(spec)
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != classHomework {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	choose(t, m, "hw3")
	choose(t, m, "Edit homework")
	choose(t, m, "Title")
	m.field.SetValue("Edited research")
	key(m, tea.KeyEnter)
	finishOps(t, m, key(m, tea.KeyCtrlS))
	key(m, tea.KeyEnter)
	if m.page != classHomeworkActions || m.hw.Title != "Edited research" || m.hw.ClassID != class.ID {
		t.Fatal(m.View())
	}
	data, err := os.ReadFile(spec)
	if err != nil || string(data) != rubric {
		t.Fatalf("source rubric %q, error %v", data, err)
	}
	choose(t, m, "Grade submissions")
	if m.page != folderPath || m.chosenClass.ID != class.ID {
		t.Fatal(m.View())
	}
	m.field.SetValue(submission)
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != ready {
		t.Fatal(m.View())
	}
	batch := key(m, tea.KeyEnter)().(tea.BatchMsg)
	m.Update(batch[0]()) // The fixture emits one buffered grading progress message.
	if m.page != review || len(provider.calls) != 1 || provider.calls[0] != "0042" {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	choose(t, m, "View grades")
	if m.page != students || !strings.Contains(m.View(), "Ada Test") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	finishOps(t, m, key(m, tea.KeyEsc))
	if m.page != classHomework || !strings.Contains(m.View(), "Edited research   ·   1 graded") {
		t.Fatal(m.View())
	}
	finishOps(t, m, letter(m, "v"))
	if m.page != cohortGrades || !strings.Contains(m.View(), "6.00/10") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	finishOps(t, m, letter(m, "x"))
	key(m, tea.KeyEsc)
	if m.page != classHomework {
		t.Fatal(m.View())
	}
}

func TestNewHomeworkStartsInSelectedOffering(t *testing.T) {
	m, _ := fixture(t)
	class, _ := seedOfferingGrades(t, m, roster.Winter, 12)
	finishOps(t, m, m.Init())
	choose(t, m, "2027 Winter MSBD5016")
	letter(m, "n")
	if m.page != specEdit || m.rubric.hw.ClassID != class.ID {
		t.Fatal(m.View())
	}
	m.rubric.hw.ID, m.rubric.hw.Title = "exam", "Final exam"
	m.rubric.hw.Questions = []grader.Question{{Title: "Question", TotalPoints: 100}}
	finishOps(t, m, key(m, tea.KeyCtrlS))
	if m.page != classHomeworkActions || m.hw.ClassID != class.ID || m.hw.Term != string(roster.Winter) {
		t.Fatal(m.View())
	}
}

func TestClassHomeworkAnswerKeyEditPreservesGrades(t *testing.T) {
	m, _ := fixture(t)
	class, original := seedOfferingGrades(t, m, roster.Fall, 0)

	finishOps(t, m, m.Init())
	choose(t, m, "2027 Fall MSBD5016")
	choose(t, m, "HW2")
	choose(t, m, "Edit homework")
	choose(t, m, "Questions")
	choose(t, m, "1. Question")
	choose(t, m, "Answer key")
	m.editor.SetValue("Revised answer")
	key(m, tea.KeyCtrlS)
	finishOps(t, m, key(m, tea.KeyCtrlS))
	if m.page != classHomeworkActions || m.message != "Homework spec saved." {
		t.Fatal(m.View())
	}
	saved, err := m.db.ClassHomeworks(m.ctx, class.ID)
	if err != nil || len(saved) != 1 || saved[0].GradebookID() != original.GradebookID() || saved[0].Questions[0].Answer != "Revised answer" {
		t.Fatalf("answer key edit did not update the same homework: %+v, %v", saved, err)
	}
	key(m, tea.KeyEnter)
	choose(t, m, "View grades")
	if m.page != students || len(m.records) != 1 || !m.records[0].Complete || len(m.records[0].Grades) != 1 ||
		m.records[0].Grades[0].Score != 0 || m.records[0].Grades[0].Feedback != "Reviewed." {
		t.Fatalf("answer key edit changed saved grades: %+v\n%s", m.records, m.View())
	}
}

func TestClassHomeworkSavesRevisedGradedRubricAsNew(t *testing.T) {
	m, _ := fixture(t)
	class, original := seedOfferingGrades(t, m, roster.Fall, 12)
	reserved := original
	reserved.ID, reserved.RecordID = "reserved", ""
	if err := m.db.CreateHomework(m.ctx, reserved, t.TempDir()); err != nil {
		t.Fatal(err)
	}

	finishOps(t, m, m.Init())
	choose(t, m, "2027 Fall MSBD5016")
	choose(t, m, "HW2")
	choose(t, m, "Edit homework")
	choose(t, m, "Questions")
	choose(t, m, "1. Question")
	choose(t, m, "Description")
	m.editor.SetValue("Revised criteria")
	key(m, tea.KeyCtrlS)
	finishOps(t, m, key(m, tea.KeyCtrlS))
	if view := m.View(); m.page != specConflict || !strings.Contains(view, "Q1 has saved grading data") || !strings.Contains(view, "Replace existing homework") {
		t.Fatal(view)
	}
	choose(t, m, "Save as new homework")
	if m.page != specCopy {
		t.Fatal(m.View())
	}

	m.field.SetValue(reserved.ID)
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != specCopy || !strings.Contains(m.message, "already in use") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	const revisedID = "hw2-revised"
	m.field.SetValue(revisedID)
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != classHomeworkActions || m.hw.ID != revisedID || m.hw.ClassID != class.ID || m.hw.Questions[0].Description != "Revised criteria" {
		t.Fatal(m.View())
	}
	revised, err := m.db.Records(m.ctx, m.hw.GradebookID())
	if err != nil || len(revised) != 0 {
		t.Fatalf("revised homework records: %+v, %v", revised, err)
	}
	saved, err := m.db.Records(m.ctx, original.GradebookID())
	if err != nil || len(saved) != 1 || !saved[0].Complete || len(saved[0].Grades) != 1 ||
		saved[0].Grades[0].Score != 12 || saved[0].Grades[0].Feedback != "Reviewed." {
		t.Fatalf("original homework records: %+v, %v", saved, err)
	}
	key(m, tea.KeyEnter)
	finishOps(t, m, key(m, tea.KeyEsc))
	if m.page != classHomework || m.course.homeworks[m.cursor].Homework.ID != revisedID {
		t.Fatal(m.View())
	}
	choose(t, m, "HW2")
	if m.hw.ID != original.ID || m.hw.Questions[0].Description != original.Questions[0].Description {
		t.Fatalf("original rubric was edited: %+v", m.hw)
	}
}

func TestClassHomeworkReplacesGradedRubricAfterConfirmation(t *testing.T) {
	m, _ := fixture(t)
	class, original := seedOfferingGrades(t, m, roster.Fall, 12)
	withSecondQuestion := original
	withSecondQuestion.Questions = append(withSecondQuestion.Questions, grader.Question{Title: "Second question", TotalPoints: 10})
	if err := m.db.UpdateHomework(m.ctx, original, withSecondQuestion); err != nil {
		t.Fatal(err)
	}
	if err := m.db.UpdateScore(m.ctx, original.GradebookID(), "0042", 1, 8); err != nil {
		t.Fatal(err)
	}

	finishOps(t, m, m.Init())
	choose(t, m, "2027 Fall MSBD5016")
	choose(t, m, "HW2")
	choose(t, m, "Edit homework")
	choose(t, m, "Questions")
	choose(t, m, "1. Question")
	choose(t, m, "Description")
	m.editor.SetValue("Revised criteria")
	key(m, tea.KeyCtrlS)
	key(m, tea.KeyEsc)
	choose(t, m, "2. Second question")
	choose(t, m, "Answer key")
	m.editor.SetValue("Revised second answer")
	key(m, tea.KeyCtrlS)
	finishOps(t, m, key(m, tea.KeyCtrlS))
	choose(t, m, "Replace existing homework")
	if view := m.View(); m.page != specReplace || !strings.Contains(view, "will be cleared") || !strings.Contains(view, "Unchanged questions keep their grades.") {
		t.Fatal(view)
	}
	key(m, tea.KeyEnter)
	if m.page != specConflict || m.rubric.hw.Questions[0].Description != "Revised criteria" {
		t.Fatal(m.View())
	}
	before, err := m.db.Records(m.ctx, original.GradebookID())
	if err != nil || len(before) != 1 || !before[0].Complete || len(before[0].Grades) != 2 || before[0].Grades[0].Score != 12 {
		t.Fatalf("canceling replacement changed grades: %+v, %v", before, err)
	}

	choose(t, m, "Replace existing homework")
	finishOps(t, m, letter(m, "y"))
	if m.page != classHomeworkActions || m.hw.GradebookID() != original.GradebookID() || m.hw.ID != original.ID || m.hw.ClassID != class.ID {
		t.Fatal(m.View())
	}
	saved, err := m.db.ClassHomeworks(m.ctx, class.ID)
	if err != nil || len(saved) != 1 || saved[0].ID != original.ID ||
		saved[0].Questions[0].Description != "Revised criteria" || saved[0].Questions[1].Answer != "Revised second answer" {
		t.Fatalf("replacement rubric: %+v, %v", saved, err)
	}
	key(m, tea.KeyEnter)
	choose(t, m, "View grades")
	if m.page != students || len(m.records) != 1 || m.records[0].Complete || len(m.records[0].Grades) != 1 || m.records[0].Grades[0].Index != 1 || m.records[0].Grades[0].Score != 8 {
		t.Fatalf("replacement grades: %+v\n%s", m.records, m.View())
	}
}
