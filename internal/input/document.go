package input

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// maxDocumentPart bounds each decompressed XML part so a zip bomb disguised as
// a document cannot exhaust memory.
const maxDocumentPart = 64 << 20

var documentExts = map[string]bool{
	".docx": true, ".docm": true, ".dotx": true,
	".pptx": true, ".pptm": true, ".ppsx": true,
	".xlsx": true, ".xlsm": true,
	".odt": true, ".odp": true, ".ods": true,
	".doc": true, ".rtf": true,
}

// IsDocument reports whether name is an office document whose text can be
// extracted with DocumentText.
func IsDocument(name string) bool {
	return documentExts[strings.ToLower(path.Ext(name))]
}

// DocumentPDF exports an Office file to a PDF inside a temporary directory
// owned by the caller. A fresh profile isolates the headless process from any
// running LibreOffice instance.
func DocumentPDF(ctx context.Context, src, name, dir string) (string, error) {
	office := officeBinary()
	if office == "" {
		return "", errors.New("Install LibreOffice to preview the original document layout")
	}
	// Archived documents are extracted with a generic extension. Give the
	// converter the actual extension and keep its sidecars away from uploads.
	staged := filepath.Join(dir, "submission"+strings.ToLower(path.Ext(name)))
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		return "", err
	}
	profilePath := filepath.ToSlash(filepath.Join(dir, "profile"))
	if !strings.HasPrefix(profilePath, "/") {
		profilePath = "/" + profilePath
	}
	profile := url.URL{Scheme: "file", Path: filepath.ToSlash(profilePath)}
	cmd := exec.CommandContext(ctx, office, "-env:UserInstallation="+profile.String(),
		"--headless", "--convert-to", "pdf", "--outdir", dir, staged)
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("LibreOffice conversion failed: %w", err)
	}
	pdf := filepath.Join(dir, "submission.pdf")
	if info, err := os.Stat(pdf); err != nil || info.Size() == 0 {
		return "", errors.New("LibreOffice could not export this document to PDF")
	}
	return pdf, nil
}

// DocumentText extracts readable text from Word, PowerPoint, Excel,
// OpenDocument, RTF, and legacy .doc files.
func DocumentText(ctx context.Context, name string, data []byte) (string, error) {
	ext := strings.ToLower(path.Ext(name))
	var text string
	var err error
	switch ext {
	case ".doc", ".rtf":
		text, err = convertWithTool(ctx, ext, data)
	default:
		var z *zip.Reader
		z, err = zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return "", fmt.Errorf("open %s document: %w", ext, err)
		}
		switch ext {
		case ".docx", ".docm", ".dotx":
			text, err = docxText(z)
		case ".pptx", ".pptm", ".ppsx":
			text, err = pptxText(z)
		case ".xlsx", ".xlsm":
			text, err = xlsxText(z)
		case ".odt", ".odp", ".ods":
			text, err = odfText(z)
		default:
			return "", fmt.Errorf("unsupported document type %s", ext)
		}
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(collapseBlankLines(normalizeText(text))), nil
}

// DocumentImages returns embedded pictures (screenshots, diagrams) in
// document order where possible, keyed by their archive path.
func DocumentImages(name string, data []byte, limit int) []DocumentImage {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil
	}
	var images []DocumentImage
	for _, f := range z.File {
		if len(images) >= limit {
			break
		}
		dir, ext := path.Dir(f.Name), strings.ToLower(path.Ext(f.Name))
		if dir != "word/media" && dir != "ppt/media" && dir != "xl/media" && dir != "Pictures" {
			continue
		}
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
			continue
		}
		// Skip icons and bullets; they add tokens without evidence.
		if f.UncompressedSize64 < 4<<10 || f.UncompressedSize64 > maxDocumentPart {
			continue
		}
		b, err := readPart(f)
		if err != nil {
			continue
		}
		images = append(images, DocumentImage{Name: f.Name, Ext: ext, Data: b})
	}
	slices.SortStableFunc(images, func(a, b DocumentImage) int { return naturalCompare(a.Name, b.Name) })
	return images
}

// DocumentImage is a picture embedded in an office document.
type DocumentImage struct {
	Name string
	Ext  string
	Data []byte
}

func readPart(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, maxDocumentPart+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxDocumentPart {
		return nil, fmt.Errorf("%s is too large", f.Name)
	}
	return b, nil
}

func findPart(z *zip.Reader, name string) *zip.File {
	for _, f := range z.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// xmlRules describes how element local names map onto plain text.
type xmlRules struct {
	text      map[string]bool // character data is kept only inside these
	allText   bool            // keep all character data
	lineEnd   map[string]bool // newline after the element closes
	cellEnd   map[string]bool // tab after the element closes
	tab       map[string]bool
	lineBreak map[string]bool
	space     map[string]bool // ODF <text:s text:c="n"/>
}

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

func xmlText(data []byte, rules xmlRules) (string, error) {
	var b strings.Builder
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	depth := 0
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return b.String(), err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := t.Name.Local
			switch {
			case rules.text[n]:
				depth++
			case rules.tab[n]:
				b.WriteByte('\t')
			case rules.lineBreak[n]:
				b.WriteByte('\n')
			case rules.space[n]:
				count := 1
				for _, a := range t.Attr {
					if a.Name.Local == "c" {
						if c, err := strconv.Atoi(a.Value); err == nil && c > 0 && c < 1000 {
							count = c
						}
					}
				}
				b.WriteString(strings.Repeat(" ", count))
			}
		case xml.EndElement:
			n := t.Name.Local
			if rules.text[n] {
				depth--
			}
			switch {
			case rules.lineEnd[n]:
				b.WriteByte('\n')
			case rules.cellEnd[n]:
				b.WriteByte('\t')
			}
		case xml.CharData:
			if rules.allText || depth > 0 {
				b.Write(t)
			}
		}
	}
	return b.String(), nil
}

var wordRules = xmlRules{
	text:      set("t", "delText", "instrText"),
	lineEnd:   set("p", "tr"),
	cellEnd:   set("tc"),
	tab:       set("tab", "ptab"),
	lineBreak: set("br", "cr"),
}

func docxText(z *zip.Reader) (string, error) {
	var parts []string
	for _, name := range []string{"word/document.xml", "word/footnotes.xml", "word/endnotes.xml", "word/comments.xml"} {
		f := findPart(z, name)
		if f == nil {
			continue
		}
		data, err := readPart(f)
		if err != nil {
			return "", err
		}
		// Field instructions (e.g. HYPERLINK "https://github.com/...") carry
		// submitted links that are not visible in the text.
		text, err := xmlText(data, wordRules)
		if err != nil {
			return "", fmt.Errorf("parse %s: %w", name, err)
		}
		if text = strings.TrimSpace(text); text != "" {
			if name != "word/document.xml" {
				text = "[" + strings.TrimSuffix(path.Base(name), ".xml") + "]\n" + text
			}
			parts = append(parts, text)
		}
	}
	if links := relationshipLinks(z, "word/_rels/document.xml.rels"); links != "" {
		parts = append(parts, links)
	}
	if len(parts) == 0 {
		return "", errors.New("word document has no text")
	}
	return strings.Join(parts, "\n\n"), nil
}

// relationshipLinks lists external hyperlink targets, which Word stores apart
// from the visible link text.
func relationshipLinks(z *zip.Reader, name string) string {
	f := findPart(z, name)
	if f == nil {
		return ""
	}
	data, err := readPart(f)
	if err != nil {
		return ""
	}
	var rels struct {
		Rel []struct {
			Target     string `xml:"Target,attr"`
			TargetMode string `xml:"TargetMode,attr"`
			Type       string `xml:"Type,attr"`
		} `xml:"Relationship"`
	}
	if xml.Unmarshal(data, &rels) != nil {
		return ""
	}
	var links []string
	for _, r := range rels.Rel {
		if r.TargetMode == "External" && strings.HasSuffix(r.Type, "/hyperlink") {
			links = append(links, r.Target)
		}
	}
	slices.Sort(links)
	links = slices.Compact(links)
	if len(links) == 0 {
		return ""
	}
	return "[hyperlinks]\n" + strings.Join(links, "\n")
}

var drawingRules = xmlRules{
	text:      set("t"),
	lineEnd:   set("p"),
	tab:       set("tab"),
	lineBreak: set("br"),
}

var slideName = regexp.MustCompile(`^ppt/slides/slide\d+\.xml$`)

func pptxText(z *zip.Reader) (string, error) {
	var slides []*zip.File
	for _, f := range z.File {
		if slideName.MatchString(f.Name) {
			slides = append(slides, f)
		}
	}
	slices.SortFunc(slides, func(a, b *zip.File) int { return naturalCompare(a.Name, b.Name) })
	var b strings.Builder
	for i, f := range slides {
		data, err := readPart(f)
		if err != nil {
			return "", err
		}
		text, err := xmlText(data, drawingRules)
		if err != nil {
			return "", fmt.Errorf("parse %s: %w", f.Name, err)
		}
		fmt.Fprintf(&b, "--- Slide %d ---\n%s\n", i+1, strings.TrimSpace(text))
		notes := "ppt/notesSlides/notesSlide" + strings.TrimPrefix(path.Base(f.Name), "slide")
		if nf := findPart(z, notes); nf != nil {
			if data, err := readPart(nf); err == nil {
				if text, err := xmlText(data, drawingRules); err == nil && strings.TrimSpace(text) != "" {
					fmt.Fprintf(&b, "[speaker notes]\n%s\n", strings.TrimSpace(text))
				}
			}
		}
		b.WriteByte('\n')
		rels := "ppt/slides/_rels/" + path.Base(f.Name) + ".rels"
		if links := relationshipLinks(z, rels); links != "" {
			b.WriteString(links + "\n\n")
		}
	}
	if len(slides) == 0 {
		return "", errors.New("presentation has no slides")
	}
	return b.String(), nil
}

var sheetName = regexp.MustCompile(`^xl/worksheets/sheet\d+\.xml$`)

func xlsxText(z *zip.Reader) (string, error) {
	var shared []string
	if f := findPart(z, "xl/sharedStrings.xml"); f != nil {
		data, err := readPart(f)
		if err != nil {
			return "", err
		}
		var sst struct {
			SI []struct {
				Inner []byte `xml:",innerxml"`
			} `xml:"si"`
		}
		if err := xml.Unmarshal(data, &sst); err != nil {
			return "", fmt.Errorf("parse shared strings: %w", err)
		}
		for _, si := range sst.SI {
			text, _ := xmlText(append(append([]byte("<si>"), si.Inner...), "</si>"...), xmlRules{text: set("t")})
			shared = append(shared, text)
		}
	}
	var sheets []*zip.File
	for _, f := range z.File {
		if sheetName.MatchString(f.Name) {
			sheets = append(sheets, f)
		}
	}
	slices.SortFunc(sheets, func(a, b *zip.File) int { return naturalCompare(a.Name, b.Name) })
	var b strings.Builder
	for i, f := range sheets {
		data, err := readPart(f)
		if err != nil {
			return "", err
		}
		var ws struct {
			Rows []struct {
				Cells []struct {
					Ref     string `xml:"r,attr"`
					Type    string `xml:"t,attr"`
					Value   string `xml:"v"`
					Formula string `xml:"f"`
					Inline  struct {
						Inner []byte `xml:",innerxml"`
					} `xml:"is"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
		}
		if err := xml.Unmarshal(data, &ws); err != nil {
			return "", fmt.Errorf("parse %s: %w", f.Name, err)
		}
		fmt.Fprintf(&b, "--- Sheet %d ---\n", i+1)
		for _, row := range ws.Rows {
			var cells []string
			for _, c := range row.Cells {
				v := c.Value
				switch c.Type {
				case "s":
					if idx, err := strconv.Atoi(v); err == nil && idx >= 0 && idx < len(shared) {
						v = shared[idx]
					}
				case "inlineStr":
					v, _ = xmlText(append(append([]byte("<is>"), c.Inline.Inner...), "</is>"...), xmlRules{text: set("t")})
				}
				if c.Formula != "" {
					v += " [=" + c.Formula + "]"
				}
				if v != "" {
					cells = append(cells, c.Ref+": "+v)
				}
			}
			if len(cells) > 0 {
				b.WriteString(strings.Join(cells, "\t") + "\n")
			}
		}
		b.WriteByte('\n')
	}
	if len(sheets) == 0 {
		return "", errors.New("workbook has no sheets")
	}
	return b.String(), nil
}

var odfRules = xmlRules{
	text:      set("p", "h"),
	lineEnd:   set("p", "h", "table-row"),
	cellEnd:   set("table-cell"),
	tab:       set("tab"),
	lineBreak: set("line-break"),
	space:     set("s"),
}

func odfText(z *zip.Reader) (string, error) {
	f := findPart(z, "content.xml")
	if f == nil {
		return "", errors.New("OpenDocument file has no content.xml")
	}
	data, err := readPart(f)
	if err != nil {
		return "", err
	}
	// Paragraphs close inside table cells; keep the cell tab after the newline
	// readable by collapsing that pair.
	text, err := xmlText(data, odfRules)
	if err != nil {
		return "", fmt.Errorf("parse content.xml: %w", err)
	}
	return strings.ReplaceAll(text, "\n\t", "\t"), nil
}

// convertWithTool uses a locally installed converter for formats that are not
// zip-based XML: macOS textutil, then LibreOffice, then antiword for .doc.
func convertWithTool(ctx context.Context, ext string, data []byte) (string, error) {
	dir, err := os.MkdirTemp("", "grader-doc-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "document"+ext)
	if err := os.WriteFile(src, data, 0o600); err != nil {
		return "", err
	}
	var tried []string
	if runtime.GOOS == "darwin" {
		if out, err := exec.CommandContext(ctx, "textutil", "-convert", "txt", "-stdout", src).Output(); err == nil {
			return string(out), nil
		}
		tried = append(tried, "textutil")
	}
	if office := officeBinary(); office != "" {
		cmd := exec.CommandContext(ctx, office, "--headless", "--convert-to", "txt:Text", "--outdir", dir, src)
		if cmd.Run() == nil {
			if out, err := os.ReadFile(filepath.Join(dir, "document.txt")); err == nil {
				return string(out), nil
			}
		}
		tried = append(tried, "LibreOffice")
	}
	if ext == ".doc" {
		if out, err := exec.CommandContext(ctx, "antiword", src).Output(); err == nil {
			return string(out), nil
		}
		tried = append(tried, "antiword")
	}
	if ext == ".rtf" {
		// RTF is plain ASCII markup; the model can read it directly.
		return string(data), nil
	}
	return "", fmt.Errorf("convert %s: install LibreOffice or antiword (tried %s)", ext, strings.Join(tried, ", "))
}

func officeBinary() string {
	for _, name := range []string{"soffice", "libreoffice"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	if runtime.GOOS == "windows" {
		for _, env := range []string{"ProgramW6432", "ProgramFiles", "ProgramFiles(x86)"} {
			if root := os.Getenv(env); root != "" {
				binary := filepath.Join(root, "LibreOffice", "program", "soffice.exe")
				if info, err := os.Stat(binary); err == nil && info.Mode().IsRegular() {
					return binary
				}
			}
		}
	}
	if runtime.GOOS == "darwin" {
		const app = "/Applications/LibreOffice.app/Contents/MacOS/soffice"
		if _, err := os.Stat(app); err == nil {
			return app
		}
	}
	return ""
}

var blankLines = regexp.MustCompile(`\n[ \t]*\n(?:[ \t]*\n)+`)

func collapseBlankLines(s string) string {
	return blankLines.ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n")
}

var digits = regexp.MustCompile(`\d+`)

// naturalCompare orders slide2 before slide10.
func naturalCompare(a, b string) int {
	pad := func(s string) string {
		return digits.ReplaceAllStringFunc(s, func(d string) string { return fmt.Sprintf("%012s", d) })
	}
	return strings.Compare(pad(a), pad(b))
}
