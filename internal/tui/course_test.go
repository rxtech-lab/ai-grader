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
