package grader

import (
	"errors"
	"strings"
	"unicode/utf16"
)

// AnchorText checks a selected range, or finds a unique verbatim quote from the grader.
func (a *PDFAnnotation) AnchorText(text string) error {
	if a.Page != 1 || a.Bounds != nil || strings.TrimSpace(a.Quote) == "" {
		return errors.New("select text or provide a verbatim quote from the submission")
	}
	if a.TextStart != nil {
		offset := 0
		for i, r := range text {
			if offset == *a.TextStart && strings.HasPrefix(text[i:], a.Quote) {
				return nil
			}
			if offset >= *a.TextStart {
				break
			}
			offset += utf16.RuneLen(r)
		}
		return errors.New("the selected text no longer matches the submission")
	}
	start := strings.Index(text, a.Quote)
	if start < 0 || strings.Contains(text[start+1:], a.Quote) {
		return errors.New("provide a distinctive verbatim quote that occurs once in the submission")
	}
	offset := 0
	for _, r := range text[:start] {
		offset += utf16.RuneLen(r)
	}
	a.TextStart = &offset
	return nil
}
