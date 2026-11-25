package input

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"
)

func zipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDocumentText(t *testing.T) {
	const w = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
	const a = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"`
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"hw.docx", map[string]string{
			"word/document.xml": `<w:document ` + w + `><w:body><w:p><w:r><w:t>Hello</w:t></w:r><w:r><w:tab/><w:t xml:space="preserve">world </w:t></w:r></w:p>` +
				`<w:tbl><w:tr><w:tc><w:p><w:r><w:t>A1</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>B1</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`,
			"word/_rels/document.xml.rels": `<Relationships><Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="https://github.com/x/y" TargetMode="External"/></Relationships>`,
		}, []string{"Hello\tworld", "A1", "B1", "https://github.com/x/y"}},
		{"deck.pptx", map[string]string{
			"ppt/slides/slide10.xml": `<p:sld ` + a + `><a:p><a:r><a:t>Tenth</a:t></a:r></a:p></p:sld>`,
			"ppt/slides/slide2.xml":  `<p:sld ` + a + `><a:p><a:r><a:t>Second</a:t></a:r></a:p></p:sld>`,
		}, []string{"--- Slide 1 ---\nSecond", "--- Slide 2 ---\nTenth"}},
		{"grades.xlsx", map[string]string{
			"xl/sharedStrings.xml":     `<sst><si><t>Name</t></si></sst>`,
			"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row><c r="A1" t="s"><v>0</v></c><c r="B1"><f>1+1</f><v>2</v></c></row></sheetData></worksheet>`,
		}, []string{"A1: Name", "B1: 2 [=1+1]"}},
		{"essay.odt", map[string]string{
			"content.xml": `<office:document-content xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:office="o"><office:body><text:h>Title</text:h><text:p>a<text:s text:c="2"/>b</text:p></office:body></office:document-content>`,
		}, []string{"Title\na  b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !IsDocument(tc.name) {
				t.Fatalf("IsDocument(%q) = false", tc.name)
			}
			got, err := DocumentText(context.Background(), tc.name, zipBytes(t, tc.files))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("text %q missing %q", got, want)
				}
			}
		})
	}
}

func TestDocumentImagesSkipsIcons(t *testing.T) {
	data := zipBytes(t, map[string]string{
		"word/media/image2.png": strings.Repeat("x", 5000),
		"word/media/image1.png": strings.Repeat("y", 5000),
		"word/media/bullet.png": "tiny",
		"word/document.xml":     "<w/>",
	})
	images := DocumentImages("a.docx", data, 10)
	if len(images) != 2 || images[0].Name != "word/media/image1.png" {
		t.Fatalf("images = %+v", images)
	}
	if got := DocumentImages("a.docx", data, 1); len(got) != 1 {
		t.Fatalf("limit ignored: %d images", len(got))
	}
}

func TestDocumentTextRejectsCorrupt(t *testing.T) {
	if _, err := DocumentText(context.Background(), "x.docx", []byte("not a zip")); err == nil {
		t.Fatal("expected error for corrupt docx")
	}
}
