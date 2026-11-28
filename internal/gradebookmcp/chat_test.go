package gradebookmcp

import (
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/storage"
)

func TestChatToolsExcludeDestructiveTools(t *testing.T) {
	db, err := storage.Open(t.Context(), ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.NewCourseClass(t.Context(), roster.Summary{Name: "Blockchain", CourseNumber: "MSBD5017", Term: roster.Fall, Year: 2027}); err != nil {
		t.Fatal(err)
	}
	tools, closeTools, err := ChatTools(t.Context(), db, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer closeTools()
	var list func() (string, error)
	for _, tool := range tools {
		if strings.HasPrefix(tool.Name, "delete_") {
			t.Fatalf("destructive tool %s exposed to chat", tool.Name)
		}
		if tool.Name == "list_classes" {
			call := tool.Call
			list = func() (string, error) { return call(t.Context(), []byte(`{}`)) }
		}
	}
	if list == nil {
		t.Fatal("list_classes missing")
	}
	out, err := list()
	if err != nil || !strings.Contains(out, "MSBD5017") {
		t.Fatalf("list_classes %q %v", out, err)
	}
}
