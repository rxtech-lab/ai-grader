package bootstrap

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExplicitImportOfLegacySQLiteURI(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, ".env")
	data := "UNRELATED=unused\nexport TURSO_DATABASE_URL='file:grade%20book.db'\n"
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := importLegacy(dir)
	if err != nil || p.Kind != "sqlite" || p.Location != filepath.Join(dir, "grade book.db") {
		t.Fatal(p, err)
	}
	original, err := os.ReadFile(file)
	if err != nil || string(original) != data {
		t.Fatal("explicit import changed the plaintext source", err)
	}
	if _, err := os.Stat(p.Location); !os.IsNotExist(err) {
		t.Fatal("import created a gradebook")
	}
	if err := os.WriteFile(file, []byte("SQLITE_PATH=file:grade.db?mode=ro"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := importLegacy(dir); err == nil {
		t.Fatal("discarded a legacy read-only constraint")
	}
}
