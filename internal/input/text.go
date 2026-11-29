package input

import (
	"bytes"
	"path"
	"strings"
	"unicode/utf8"
)

// IsText reports whether a file has a supported plain-text preview.
func IsText(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".txt", ".md", ".markdown", ".py", ".js", ".jsx", ".ts", ".tsx", ".sol", ".go",
		".java", ".c", ".cpp", ".h", ".rs", ".swift", ".csv", ".tsv", ".json", ".yaml", ".yml",
		".toml", ".xml", ".html", ".css", ".ipynb", ".r", ".sql", ".sh", ".log":
		return true
	}
	return false
}

// PlainText normalizes line endings and the UTF-8 BOM so grading and review
// anchor quotes against the same text.
func PlainText(data []byte) (string, bool) {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", false
	}
	return normalizeText(string(data)), true
}

func normalizeText(text string) string {
	text = strings.TrimPrefix(text, "\ufeff")
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}
