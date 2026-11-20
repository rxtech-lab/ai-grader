package input

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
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

func TestDiscovery(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "section")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	p := writeFile(t, sub, "Lee_0123_HW2.PDF", "pdf")
	writeFile(t, dir, "Chen_456.zip", "zip")
	got, err := Submissions(dir)
	if err != nil || len(got) != 1 || got[0].Path != p || got[0].Student.ID != "0123" {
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
	writeFile(t, dir, "Lee_0123_new.pdf", "duplicate")
	if _, err := Submissions(dir); err == nil {
		t.Fatal("conflicting submissions accepted")
	}
}
