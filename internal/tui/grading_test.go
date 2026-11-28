package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/viewer"
)

type liveOutputProvider struct{ updates <-chan string }

func TestActiveQuestionAndDeductionReasons(t *testing.T) {
	m, _ := fixture(t)
	m.hw.Questions = []grader.Question{{Title: "A", TotalPoints: 2}, {Title: "B", TotalPoints: 4}, {Title: "C", TotalPoints: 4}}
	m.liveGrades = map[int]grader.Grade{}
	m.liveDrawings = map[int]grader.PDFAnnotations{}
	m.applyGradingUpdate(gradingUpdate{event: agent.Event{Kind: agent.EventQuestion, Grade: grader.Grade{Index: 2}}})
	if board := m.scoreboard(42, 3); !strings.Contains(board, "Q3") || !strings.Contains(board, "Grading") || !strings.Contains(board, "0/3 graded") {
		t.Fatal("offscreen active question was not visible", board)
	}
	zero, two := 0.0, 2.0
	g := grader.Grade{Index: 2, Score: 2, Feedback: "The original question feedback.", Annotations: grader.PDFAnnotations{
		{Part: "(a)", Deducted: &zero, Note: "Lengthy praise."},
		{Part: "(b)(ii)", Deducted: &two, Note: "Units are missing."},
	}}
	m.applyGradingUpdate(gradingUpdate{event: agent.Event{Kind: agent.EventAnnotation, Grade: grader.Grade{Index: 2, Annotations: g.Annotations}}})
	live := m.viewerLive()
	if live.Question == nil || *live.Question != 2 || len(live.Grades) != 0 || !strings.Contains(live.Log[len(live.Log)-1].Text, "Units are missing.") {
		t.Fatalf("live feedback before scoring: %+v", live)
	}
	m.applyGradingUpdate(gradingUpdate{event: agent.Event{Kind: agent.EventGrade, Grade: g}})
	for _, s := range []string{strings.Join(m.gradingLines(76), "\n"), strings.Join(m.assessmentLines([]grader.Grade{g}, "", 76), "\n"), m.viewerLive().Log[2].Text} {
		if !strings.Contains(s, "2 points deducted") || !strings.Contains(s, "(b)(ii)") || !strings.Contains(s, "Units are missing.") || !strings.Contains(s, g.Feedback) || strings.Contains(s, "Lengthy praise.") {
			t.Fatal(s)
		}
	}
	g.Score = 1
	if g.LossComment(4) != g.Feedback {
		t.Fatal("a partial allocation hid other reasons")
	}
}

func TestLossCommentPreservesBTCPurchaseReason(t *testing.T) {
	const note = "The screenshot shows a wallet balance. Provide a matching purchase receipt, wallet history entry, or transaction ID."
	const reason = "The wallet balance does not verify the BTC purchase."
	const breakdown = "−1.5 · 1.2 Transactions and Supporting Evidence — BTC purchase  " + note
	loss := 1.5
	g := grader.Grade{Score: 8.5, Feedback: note + "\n" + reason, Annotations: grader.PDFAnnotations{
		{Part: "1.2 Transactions and Supporting Evidence — BTC purchase", Deducted: &loss, Note: note},
	}}
	if got, want := g.LossComment(10), reason+"\n"+breakdown; got != want {
		t.Fatalf("deduction comment = %q, want %q", got, want)
	}
	g.Score, g.Feedback = 8, ""
	if got := g.LossComment(10); got != breakdown {
		t.Fatalf("deduction comment with only a partial annotation = %q, want %q", got, breakdown)
	}
}

func (p liveOutputProvider) Grade(ctx context.Context, _ agent.Request, progress func(string)) (grader.Result, error) {
	for {
		select {
		case <-ctx.Done():
			return grader.Result{}, ctx.Err()
		case text, ok := <-p.updates:
			if !ok {
				return grader.Result{Grades: []grader.Grade{{Index: 0, Score: 6, Feedback: "Reasoned answer."}}}, nil
			}
			progress(text)
		}
	}
}

func TestGradeFollowsLiveOutput(t *testing.T) {
	m, _ := fixture(t)
	ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
	defer cancel()
	m.ctx = ctx
	updates := make(chan string)
	m.provider = liveOutputProvider{updates}
	m.show(ready)
	m.Update(tea.WindowSizeMsg{Width: 56, Height: 21})
	batch := key(m, tea.KeyEnter)().(tea.BatchMsg)
	completion := make(chan tea.Msg, 1)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		completion <- batch[0]()
	}()
	defer func() {
		cancel()
		<-workerDone
	}()
	wait := batch[1]
	show := func(text string) string {
		t.Helper()
		select {
		case updates <- text:
		case <-ctx.Done():
			t.Fatal("grading provider stopped reading progress")
		}
		if wait == nil {
			t.Fatal("grading stopped listening for progress")
		}
		msg := wait()
		if msg == nil {
			t.Fatal("grading progress did not arrive")
		}
		_, wait = m.Update(msg)
		if m.busy != gradingLabel || m.page != ready {
			t.Fatalf("grading ended before the provider finished:\n%s", m.View())
		}
		return m.View()
	}
	assertDifferentRows := func(view, first, second string) {
		t.Helper()
		firstIndex, secondIndex := strings.Index(view, first), strings.Index(view, second)
		if firstIndex < 0 || secondIndex <= firstIndex || !strings.Contains(view[firstIndex:secondIndex], "\n") {
			t.Fatalf("expected %q above %q in:\n%s", first, second, view)
		}
	}
	assertDifferentRows(show("First paragraph\nSecond paragraph"), "First paragraph", "Second paragraph")
	assertDifferentRows(show("Wrapping starts "+strings.Repeat("word ", 12)+"wrapping ends"), "Wrapping starts", "wrapping ends")
	var view string
	for step := 1; step <= 24; step++ {
		view = show(fmt.Sprintf("Progress %02d", step))
	}
	assertDifferentRows(view, "Progress 23", "Progress 24")
	if strings.Contains(view, "Progress 01") {
		t.Fatalf("the oldest update should scroll out of view:\n%s", view)
	}
	key(m, tea.KeyUp)
	view = m.View()
	if !strings.Contains(view, "Progress 23") || strings.Contains(view, "Progress 24") {
		t.Fatalf("Up should move the viewport away from the latest update:\n%s", view)
	}
	view = show("Progress 25")
	if !strings.Contains(view, "Progress 23") || strings.Contains(view, "Progress 24") || strings.Contains(view, "Progress 25") {
		t.Fatalf("new progress should leave the scrolled viewport in place:\n%s", view)
	}
	key(m, tea.KeyEnd)
	assertDifferentRows(m.View(), "Progress 24", "Progress 25")
	assertDifferentRows(show("Progress 26"), "Progress 25", "Progress 26")
	close(updates)
	select {
	case msg := <-completion:
		m.Update(msg)
	case <-ctx.Done():
		t.Fatal("grading did not complete after the provider finished")
	}
	if m.page != review || !strings.Contains(m.View(), "Reasoned answer.") {
		t.Fatalf("grading should finish in the review screen:\n%s", m.View())
	}
}

type streamingProvider struct{ release chan struct{} }

func (p streamingProvider) Grade(ctx context.Context, req agent.Request, progress func(string)) (grader.Result, error) {
	progress("Grading submission")
	req.Events(agent.Event{Kind: agent.EventReasoning, ItemID: "r1", Text: "Checking the "})
	req.Events(agent.Event{Kind: agent.EventReasoning, ItemID: "r1", Text: "derivation"})
	if err := req.Events(agent.Event{Kind: agent.EventGrade, Grade: grader.Grade{Index: 0, Score: 7, Feedback: "Mostly right."}}); err != nil {
		return grader.Result{}, err
	}
	select {
	case <-p.release:
	case <-ctx.Done():
		return grader.Result{}, ctx.Err()
	}
	return grader.Result{}, errors.New("provider stopped")
}

func TestGradeShowsAndPersistsLiveQuestionGrades(t *testing.T) {
	m, _ := fixture(t)
	m.hw.Questions = append(m.hw.Questions, grader.Question{Title: "Second question", TotalPoints: 10})
	if err := m.db.Prepare(m.ctx, m.hw, m.queue); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	m.provider = streamingProvider{release}
	m.show(ready)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	batch := key(m, tea.KeyEnter)().(tea.BatchMsg)
	completion := make(chan tea.Msg, 1)
	go func() { completion <- batch[0]() }()
	wait := batch[1]
	var url string
	m.openBrowser = func(address string) error { url = address; return nil }
	letter(m, "o")
	defer m.closeViewer()
	for i := 0; i < 4; i++ { // Status, two reasoning fragments, and the grade.
		_, wait = m.Update(wait())
	}
	view := m.View()
	snapshot := readViewer(t, url)
	if snapshot.Live.Phase != "grading" || len(snapshot.Live.Grades) != 1 || snapshot.Live.Question == nil || *snapshot.Live.Question != 0 || snapshot.Live.Log[1].Text != "Checking the derivation" {
		t.Fatalf("browser did not receive the active turn: %+v", snapshot.Live)
	}
	for _, want := range []string{"Live output", "Checking the derivation", "Recorded Q1 Question · 7/10", "1/2 graded"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in:\n%s", want, view)
		}
	}
	records, err := m.db.Records(m.ctx, m.hw.ID)
	if err != nil || len(records) == 0 || records[0].Student.ID != "1" || len(records[0].Grades) != 1 || records[0].Grades[0].Score != 7 {
		t.Fatalf("live grade was not saved: %+v %v", records, err)
	}
	close(release)
	m.Update(<-completion)
	if m.message != "provider stopped" {
		t.Fatalf("expected provider error, got %q", m.message)
	}
	snapshot = readViewer(t, url)
	if snapshot.Live.Phase != "error" || snapshot.Students[0].Grades[0].Score != 7 {
		t.Fatalf("partial result lost after interruption: %+v", snapshot)
	}
	if cmd := letter(m, "n"); cmd != nil || m.current != 1 || m.page != ready || m.skipped != 1 || m.saved != 0 {
		t.Fatalf("manual skip did not move to the next submission: %s", m.View())
	}
	snapshot = readViewer(t, url)
	if snapshot.Live.Phase != "ready" || snapshot.Live.Submission != 1 || len(snapshot.Live.Grades) != 0 {
		t.Fatalf("viewer did not follow the skip: %+v", snapshot.Live)
	}
	records, err = m.db.StudentRecords(m.ctx, m.hw.ID, "1")
	if err != nil || len(records) != 1 || records[0].Complete || len(records[0].Grades) != 1 || records[0].Grades[0].Score != 7 {
		t.Fatalf("skip changed the partial grade: %+v, %v", records, err)
	}
}

func TestSkipGradingErrorResumesAuto(t *testing.T) {
	m, p := fixture(t)
	p.err = errors.New("unreadable submission")
	m.show(ready)
	batch := key(m, tea.KeyShiftTab)().(tea.BatchMsg)
	if _, cmd := m.Update(batch[0]()); cmd != nil || m.current != 0 || m.skipped != 0 {
		t.Fatal("advanced before the instructor chose to skip")
	}
	view := m.View()
	for _, want := range []string{"Grading failed", "Alex (1)", "unreadable submission", "N skip submission and resume auto grading"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in %s", want, view)
		}
	}
	p.err = nil
	cmd := letter(m, "N")
	if cmd == nil || m.message != "" || m.current != 1 || m.skipped != 1 || m.busy != gradingLabel {
		t.Fatalf("skip did not resume grading: %s", m.View())
	}
	batch = cmd().(tea.BatchMsg)
	m.Update(batch[0]())
	if m.page != review || m.saved != 1 || strings.Join(p.calls, ",") != "1,2" {
		t.Fatalf("unexpected grading sequence: %v, %s", p.calls, m.View())
	}
	records, err := m.db.StudentRecords(m.ctx, m.hw.ID, "1")
	if err != nil || len(records) != 1 || records[0].Complete || len(records[0].Grades) != 0 {
		t.Fatalf("skip created grades for the failed student: %+v, %v", records, err)
	}
}

func TestGradingErrorCanStayOrSkipLastSubmission(t *testing.T) {
	m, p := fixture(t)
	p.err = errors.New("unreadable submission")
	m.selectSubmission(len(m.queue) - 1)
	batch := key(m, tea.KeyShiftTab)().(tea.BatchMsg)
	m.Update(batch[0]())
	key(m, tea.KeyEnter)
	if m.auto || m.page != ready || m.current != 1 || m.message != "" || m.skipped != 0 {
		t.Fatalf("dismissal should stay at the manual grading prompt: %s", m.View())
	}

	// An unrelated error on the same screen must still just dismiss with N.
	m.message, m.messageKind = "Another operation failed", errorMessage
	letter(m, "N")
	if m.current != 1 || m.skipped != 0 || m.message != "" {
		t.Fatal("unrelated error skipped a student")
	}

	batch = letter(m, "y")().(tea.BatchMsg)
	m.Update(batch[0]())
	letter(m, "n")
	if m.page != finished || m.current != len(m.queue) || m.skipped != 1 || m.saved != 0 || !strings.Contains(m.View(), "1 skipped") {
		t.Fatalf("wrong summary after skipping the final submission: %s", m.View())
	}
}

type browserSnapshot struct {
	Live     viewer.Live
	Students []viewer.Student
	Files    []struct {
		Name, URL  string
		Submission int
	}
}

func readViewer(t *testing.T, url string) browserSnapshot {
	t.Helper()
	r, err := http.Get(url + "api/session")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var s browserSnapshot
	if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGradePageArrowsBrowseQueueAndMoveBrowser(t *testing.T) {
	m, provider := fixture(t)
	m.queue[0].Path = "Alex_1_answer.pdf"
	m.queue[0].AdditionalPaths = []string{"Alex_1_notes.txt"}
	m.queue[1].Path = "Blair_2.pdf"
	m.show(ready)
	m.cursor = 1
	var url string
	m.openBrowser = func(address string) error { url = address; return nil }
	letter(m, "o")
	defer m.closeViewer()
	key(m, tea.KeyLeft)
	if m.current != 0 || m.cursor != 1 {
		t.Fatal("left at the first student should keep the selected upload")
	}
	key(m, tea.KeyRight)
	key(m, tea.KeyRight)
	s := readViewer(t, url)
	if m.current != 1 || m.page != ready || m.cursor != 0 || s.Live.Submission != 1 || s.Students[1].ID != "2" || m.skipped != 0 || m.saved != 0 || len(provider.calls) != 0 {
		t.Fatalf("browsing triggered grading, skipped a student, or lost browser sync: %s %+v", m.View(), s)
	}
	batch := key(m, tea.KeyEnter)().(tea.BatchMsg)
	key(m, tea.KeyLeft)
	if m.current != 1 {
		t.Fatal("moved away from an in-flight grade")
	}
	m.Update(batch[0]())
	m.auto = true
	oldTimer := m.timer
	key(m, tea.KeyLeft)
	m.Update(advanceMsg{id: oldTimer})
	if m.current != 0 || m.page != ready || m.auto || m.saved != 1 || m.skipped != 0 || len(provider.calls) != 1 || provider.calls[0] != "2" {
		t.Fatal(m.View(), provider.calls)
	}
	s = readViewer(t, url)
	if s.Live.Submission != 0 || s.Live.Phase != "ready" || len(s.Live.Log) != 0 || s.Students[1].Grades[0].Score != 6 {
		t.Fatalf("wrong student or stale activity after navigating back: %+v", s)
	}
	key(m, tea.KeyRight)
	if !m.alreadyGraded() || !strings.Contains(m.View(), "already has grades") {
		t.Fatal("lost the saved result when revisiting a student")
	}
}

func TestReviewOpensBrowserViewerAndSyncsScoreEdits(t *testing.T) {
	m, _ := fixture(t)
	m.queue[0].Path = putFile(t, t.TempDir(), "Alex_1.pdf", "%PDF-1.4")
	var opened string
	m.openBrowser = func(url string) error { opened = url; return nil }
	m.show(ready)
	batch := key(m, tea.KeyEnter)().(tea.BatchMsg)
	m.Update(batch[0]())
	if m.page != review {
		t.Fatal(m.View())
	}
	wait := letter(m, "o")
	defer m.closeViewer()
	if opened == "" || wait == nil || !strings.Contains(m.View(), "Review page open at") {
		t.Fatalf("viewer not opened: %q\n%s", opened, m.View())
	}
	res, err := http.Post(opened+"api/score", "application/json", strings.NewReader(`{"studentId":"1","index":0,"score":9}`))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("save %v %v", res, err)
	}
	res.Body.Close()
	m.Update(wait())
	if m.result.Grades[0].Score != 9 || !strings.Contains(m.View(), "18.0 / 20") || !strings.Contains(m.View(), "Q1 changed to 9/10") {
		t.Fatalf("review not updated:\n%s", m.View())
	}
	records, err := m.db.Records(m.ctx, m.hw.ID)
	if err != nil || records[0].Grades[0].Score != 9 {
		t.Fatalf("score not saved: %+v %v", records, err)
	}
}

func TestViewGradesOpensBrowserAndSyncsSavedEdits(t *testing.T) {
	m, provider := fixture(t)
	_, hw := seedOfferingGrades(t, m, roster.Fall, 12)
	blair := m.queue[1].Student
	if err := m.db.Prepare(m.ctx, hw, []grader.Submission{m.queue[1]}); err != nil {
		t.Fatal(err)
	}
	if err := m.db.Save(m.ctx, hw, blair, grader.Result{Grades: []grader.Grade{{Index: 0, Score: 16}}}); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join("submissions", "hand-ins")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	rubric, err := json.Marshal(hw)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, "submissions", "hand-ins.json", string(rubric))
	putFile(t, folder, "Ada_0042.txt", "Ada's answer")
	putFile(t, folder, "Ada_0042_notes.txt", "Ada's notes")
	putFile(t, folder, "Blair_2.txt", "Blair's answer")
	finishOps(t, m, m.Init())
	choose(t, m, "2027 Fall MSBD5016")
	choose(t, m, "HW2")
	choose(t, m, "View grades")
	if !strings.Contains(m.View(), "O WebUI") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyDown)
	var opened string
	m.openBrowser = func(url string) error { opened = url; return nil }
	wait := letter(m, "o")
	defer m.closeViewer()
	if wait == nil || opened == "" || !strings.Contains(m.View(), opened) {
		t.Fatal("saved grades did not open in the browser", m.View())
	}
	s := readViewer(t, opened)
	if len(s.Students) != 2 || s.Students[s.Live.Submission].ID != blair.ID || len(provider.calls) != 0 || len(s.Files) != 3 {
		t.Fatalf("wrong saved session: %+v", s)
	}
	if s.Files[0].Submission != 0 || s.Files[1].Submission != 0 || s.Files[2].Submission != 1 {
		t.Fatalf("files associated with the wrong saved records: %+v", s.Files)
	}
	key(m, tea.KeyUp)
	if s := readViewer(t, opened); s.Students[s.Live.Submission].ID != "0042" {
		t.Fatalf("browser did not follow the terminal selection: %+v", s)
	}
	res, err := http.Post(opened+"api/score", "application/json", strings.NewReader(`{"studentId":"0042","index":0,"score":10}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatal(res.Status)
	}
	m.Update(wait())
	if !strings.Contains(m.View(), "Q1 changed to 10/20") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	if m.grade().Score != 10 {
		t.Fatal(m.View())
	}
	letter(m, "e")
	m.field.SetValue("13")
	key(m, tea.KeyEnter)
	finishOps(t, m, letter(m, "y"))
	s = readViewer(t, opened)
	if s.Students[0].Grades[0].Score != 13 || s.Students[0].Grades[0].Feedback != "Reviewed." {
		t.Fatalf("browser did not receive the saved terminal edit: %+v", s)
	}
	records, err := m.db.Records(m.ctx, hw.GradebookID())
	if err != nil || records[0].Grades[0].Score != 13 {
		t.Fatalf("grade not saved: %+v, %v", records, err)
	}
	key(m, tea.KeyEnter) // Dismiss the save notice.
	key(m, tea.KeyEsc)
	key(m, tea.KeyEsc)
	source := putFile(t, t.TempDir(), "Ada_0042_relocated.txt", "Original files moved")
	letter(m, "f")
	m.field.SetValue(source)
	finishOps(t, m, key(m, tea.KeyEnter))
	s = readViewer(t, opened)
	if len(s.Files) != 1 || s.Files[0].Name != "Ada_0042_relocated.txt" || s.Files[0].Submission != 0 {
		t.Fatalf("explicit source did not replace the automatically discovered files: %+v", s.Files)
	}
	res, err = http.Get(opened + "files/0")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != http.StatusOK || string(data) != "Original files moved" {
		t.Fatalf("saved upload preview returned %s: %q (%v)", res.Status, data, err)
	}
	server := m.viewer.server
	key(m, tea.KeyEsc)
	if m.page != classHomeworkActions || m.viewer.server != nil {
		t.Fatal("saved viewer survived leaving View grades", m.View())
	}
	select {
	case <-server.Done():
	default:
		t.Fatal("saved viewer did not shut down")
	}
}
