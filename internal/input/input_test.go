package input

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRosterCSV(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "class.csv", "\ufeffStudent ID,Student Name,Course\r\n0007,\"Chan, Ada\",Algebra\r\n,李明,Algebra\r\n")
	r, err := ReadRoster(path)
	if err != nil || r.ClassHint != "Algebra" || len(r.Members) != 2 || r.Members[0].ID != "0007" || r.Members[0].Name != "Chan, Ada" || r.Members[1].Name != "李明" {
		t.Fatalf("roster %+v, %v", r, err)
	}
	for _, header := range []string{"", "Name\n"} {
		r, err := ReadRoster(writeFile(t, dir, "names.csv", header+"Alex\nBlair\n"))
		if err != nil || len(r.Members) != 2 || r.Members[0].ID != "" || r.Members[0].Name != "Alex" {
			t.Fatalf("names only %+v, %v", r, err)
		}
	}
	separate, err := ReadRoster(writeFile(t, dir, "names.csv", "Family Name,Given Name,Student Number\nChan,Ada,009\n"))
	if err != nil || separate.Members[0].Name != "Ada Chan" || separate.Members[0].ID != "009" {
		t.Fatalf("split name %+v, %v", separate, err)
	}
	for _, bad := range []string{"Name\n", "Name,ID\nAlex,1\nBlair,1", "Name\nLee\nLee", "Name,ID\n,1", "Name,ID\nA,1,extra", "a,b\nc,d"} {
		if _, err := ReadRoster(writeFile(t, dir, "bad.csv", bad)); err == nil {
			t.Errorf("accepted invalid roster %q", bad)
		}
	}
}

func TestSpecSaveDetectsChangedSource(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "quiz.yml", "id: hw\ntitle: Quiz\ndescription: ''\ntotalPoints: 5\nquestions: [{title: Q, description: '', totalPoints: 5}]\n")
	src, err := OpenHomework(path)
	if err != nil {
		t.Fatal(err)
	}
	external := src.Text + "# added outside the grader\n"
	writeFile(t, dir, "quiz.yml", external)
	revised := src.Homework
	revised.Title = "Revised"
	if _, err := src.Save(revised); err == nil {
		t.Fatal("overwrote another edit")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != external {
		t.Fatalf("original lost: %s, %v", got, err)
	}
}

func TestStructuredSavePreservesMetadataAndIndependentQuestions(t *testing.T) {
	dir := t.TempDir()
	for name, spec := range map[string]string{
		"quiz.yaml": "# rubric notes\nid: hw\ntitle: Quiz\ndescription: ''\ntotalPoints: 4\nx-course: Section-B\nquestions:\n  - &item {title: Q1, description: '', totalPoints: 2, answer: Green}\n  - {<<: *item, title: Q2}\n",
		"quiz.json": `{"id":"hw","title":"Quiz","description":"","totalPoints":4,"x-course":"Section-B","questions":[{"title":"Q1","description":"","totalPoints":2,"answer":"Green"},{"title":"Q2","description":"","totalPoints":2,"answer":"Green"}]}`,
	} {
		src, err := OpenHomework(writeFile(t, dir, name, spec))
		if err != nil {
			t.Fatal(err)
		}
		draft := src.Homework
		draft.Questions = slices.Clone(draft.Questions)
		draft.Questions[0].Answer = "Blue"
		draft.Questions[1].Answer = ""
		saved, err := src.Save(draft)
		if err != nil || saved.Homework.Questions[0].Answer != "Blue" || saved.Homework.Questions[1].Answer != "" || !strings.Contains(saved.Text, "Section-B") {
			t.Fatalf("%s: %v, %v", name, saved, err)
		}
	}
}

func TestHomeworkFormats(t *testing.T) {
	dir := t.TempDir()
	for name, spec := range map[string]string{
		"example.yaml": "id: hw\ntitle: Quiz\ndescription: ''\ntotalPoints: 100\nquestions:\n  - title: Q1\n    description: ''\n    totalPoints: 10",
		"example.json": `{"id":"hw","title":"Quiz","description":"","questions":[{"title":"Q1","description":"","totalPoints":10}],"totalPoints":100}`,
	} {
		hw, err := ReadHomework(writeFile(t, dir, name, spec))
		if err != nil || hw.TotalPoints != 100 || hw.Questions[0].TotalPoints != 10 {
			t.Fatalf("%s: %+v, %v", name, hw, err)
		}
	}
	bad := `{"id":"hw","title":"Quiz","description":"","totalPoints":0,"questions":[{"title":"Q","description":""}]}`
	if _, err := ReadHomework(writeFile(t, dir, "bad.json", bad)); err == nil {
		t.Fatal("missing question total accepted")
	}
}

func TestHomeworkFilesStaysInWorkspace(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	const spec = `{"id":"quiz","title":"Quiz","description":"","totalPoints":5,"questions":[{"title":"Q","description":"","totalPoints":5}]}`
	for _, subdir := range []string{"assignments", ".git", "node_modules", "vendor"} {
		dir := filepath.Join(root, subdir)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, dir, "nested.YML", spec)
	}
	first := writeFile(t, root, "arithmetic.json", spec)
	writeFile(t, root, "homework_schema.json", `{"type":"object"}`)
	writeFile(t, root, "broken.yaml", "questions: [")
	writeFile(t, root, ".backup.yaml", spec)
	foreign := writeFile(t, outside, "other.yaml", spec)
	if err := os.Symlink(outside, filepath.Join(root, "other-course")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreign, filepath.Join(root, "external.yaml")); err != nil {
		t.Fatal(err)
	}
	files, err := HomeworkFiles(context.Background(), root)
	if err != nil || len(files) != 2 || files[0].Path != first || files[1].Path != filepath.Join(root, "assignments", "nested.YML") {
		t.Fatalf("discovered %+v, %v", files, err)
	}
}

func TestDiscovery(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "section")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	p := writeFile(t, sub, "Lee_0123_HW2.PDF", "pdf")
	writeFile(t, dir, "Chen_456.zip", "zip")
	got, err := Submissions(dir)
	if err != nil || len(got) != 2 || got[1].Path != p || got[1].Student.ID != "0123" {
		t.Fatalf("directory: %+v, %v", got, err)
	}
	got, err = Submissions(filepath.Join(dir, "**", "*.zip"))
	if err != nil || len(got) != 1 || got[0].Student.Name != "Chen" {
		t.Fatalf("glob: %+v, %v", got, err)
	}
	archive := writeFile(t, dir, "Chen_456.tar.gz", "archive")
	got, err = Submissions(archive)
	if err != nil || len(got) != 1 || got[0].Student.ID != "456" {
		t.Fatalf("compound extension: %+v, %v", got, err)
	}
	second := writeFile(t, dir, "Lee_0123_new.pdf", "second document")
	writeFile(t, dir, ".DS_Store", "metadata")
	writeFile(t, dir, "README.txt", "instructions")
	got, err = Submissions(dir)
	if err != nil || len(got) != 2 || !slices.Equal(got[1].Files(), []string{second, p}) || len(got[0].Files()) != 2 {
		t.Fatalf("multi-upload directory: %+v, %v", got, err)
	}
	got, err = Submissions(filepath.Join(dir, "**", "Lee_*"))
	if err != nil || len(got) != 1 || len(got[0].Files()) != 2 {
		t.Fatalf("multi-upload glob: %+v, %v", got, err)
	}
}

func TestGroupFilesAreIndependentUnlessTheUploaderIsKnown(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"Final_Project_Team_A.zip", "Final_Project_Team_B.zip", "Ada_001_report.pdf", "Ada_001_code.zip"} {
		writeFile(t, dir, name, "evidence")
	}
	ref := writeFile(t, dir, "team_list.csv", "reference")
	writeFile(t, dir, "grading.sqlite", "database")
	writeFile(t, dir, "grading.sqlite-wal", "database sidecar")
	subs, err := GroupSubmissions(dir, roster.Class{}, ref)
	if err != nil || len(subs) != 4 {
		t.Fatalf("team names merged: %+v, %v", subs, err)
	}
	c := roster.Class{Members: []grader.Student{{ID: "001", Name: "Ada"}}}
	subs, err = GroupSubmissions(dir, c, ref)
	if err != nil || len(subs) != 3 || len(subs[0].Files()) != 2 || subs[1].GroupKey() == subs[2].GroupKey() {
		t.Fatalf("shared upload discovery: %+v, %v", subs, err)
	}
	single, err := GroupSubmissions(subs[2].Path, c, ref)
	if err != nil || single[0].GroupKey() != subs[2].GroupKey() {
		t.Fatalf("unstable hand-in key: %+v, %v", single, err)
	}
}

func TestCanvasLateUploadsUseTheNumericStudentID(t *testing.T) {
	dir := t.TempDir()
	onTime := writeFile(t, dir, "Ada_0007_123_code.txt", "code")
	late := writeFile(t, dir, "Ada_LATE_0007_456_write_up.pdf", "pdf")
	other := writeFile(t, dir, "Blair_LATE_0042_789_handin.docx", "docx")
	literal := writeFile(t, dir, "Lee_LATE_report.txt", "literal student ID")
	for _, path := range []string{dir, filepath.Join(dir, "*")} {
		subs, err := Submissions(path)
		if err != nil || len(subs) != 3 {
			t.Fatalf("discovered %+v, %v", subs, err)
		}
		if subs[0].Student.ID != "0007" || !subs[0].CanvasLate || !slices.Equal(subs[0].Files(), []string{onTime, late}) ||
			subs[1].Student.ID != "0042" || !subs[1].CanvasLate || subs[1].Path != other ||
			subs[2].Student.ID != "LATE" || subs[2].CanvasLate || subs[2].Path != literal {
			t.Fatalf("wrong upload owners: %+v", subs)
		}
	}
	subs, err := Submissions(late)
	if err != nil || len(subs) != 1 || subs[0].Student != (grader.Student{ID: "0007", Name: "Ada"}) {
		t.Fatalf("single late file: %+v, %v", subs, err)
	}
	class := roster.Class{Members: []grader.Student{{ID: "0007"}, {ID: "0042"}}}
	subs, err = GroupSubmissions(dir, class)
	if err != nil || len(subs) != 3 || !slices.Equal(subs[0].Files(), []string{onTime, late}) {
		t.Fatalf("group uploader: %+v, %v", subs, err)
	}
}
