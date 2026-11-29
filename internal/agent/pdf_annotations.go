package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/sirily11/ai-grader/internal/grader"
)

// Coordinates are fractions of the visible page as presented to the model.
// A verbatim quote anchors selectable text to the PDF's actual word boxes.
const boundsSchema = `{"anyOf":[{"type":"null"},{"type":"object","additionalProperties":false,"required":["left","top","right","bottom"],"properties":{"left":{"type":"number","minimum":0,"maximum":1},"top":{"type":"number","minimum":0,"maximum":1},"right":{"type":"number","minimum":0,"maximum":1},"bottom":{"type":"number","minimum":0,"maximum":1}}}]}`
const annotationsSchema = `{"type":"array","items":{"type":"object","additionalProperties":false,"required":["file","page","part","note","deducted","quote","bounds"],"properties":{"file":{"type":"string"},"page":{"type":"integer","minimum":1},"part":{"type":"string"},"note":{"type":"string"},"deducted":{"type":["number","null"]},"quote":{"type":"string"},"bounds":` + boundsSchema + `}}}`

const annotationInstructions = `Annotate the student's actual answers in submitted PDFs, extracted Office document text, and plain-text files. Inspect every question, including each nested subquestion and lettered or numbered subpart in the rubric or hand-in. Include a separate annotation for every answered part with locatable evidence, including correct parts. Use the printed part label or nested rubric title and the exact upload label. For a deduction, write a short note that makes sense on its own. Name the error or missing evidence at that location and explain why it costs points before suggesting a correction. For a correct part, use "Full credit." Marks may span different pages or files within the same question. For Office and plain text, use page 1, null bounds, and a verbatim quote that occurs only once in the supplied file text. Include nearby words if the answer repeats. For PDF use its one-based page and copy a short distinctive verbatim quote when text is selectable. For handwriting, calculations, diagrams or repeated PDF text, give tight bounds around the actual answer: left, top, right, bottom as fractions from 0 to 1 of the displayed page, origin top left, x rightwards and y downwards. A unique PDF quote may use null bounds; visual marks need bounds. Use an empty quote for a diagram in a PDF. Mark the student's work, not the question heading. Never invent a location for a missing answer or use an instructor reference; explain missing evidence in question feedback. Set deducted to the points lost for that part if the rubric supports it, zero for full credit and null for an unallocated amount. Account for each deduction once. Return an empty annotations array when there is no locatable evidence. Keep one numerical grade per top-level question.`

type pdfEvidence struct {
	source string
	images []string
	pages  map[int][]pdfWord
}

type pdfWord struct {
	text string
	box  grader.PDFBounds
}

type annotationSource struct {
	pdf  *pdfEvidence
	text string
}

type annotationSources map[string]annotationSource

const drawPDFTool = "draw_pdf_annotations"

type drawings map[int]grader.PDFAnnotations

func drawPDFSpec(questions int) map[string]any {
	return map[string]any{"type": "function", "name": drawPDFTool,
		"description": "Draw the current set of feedback highlights on submitted PDF, Office, or plain-text answers for one top-level question. Call as you assess each subpart. Each call replaces that question's previous set, so include earlier marks to keep them. This does not record a numerical grade.",
		"inputSchema": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"index", "annotations"},
			"properties": map[string]any{"index": map[string]any{"type": "integer", "minimum": 0, "maximum": questions - 1}, "annotations": json.RawMessage(annotationsSchema)}}}
}

func (drawn drawings) tool(hw grader.Homework, sources annotationSources, events func(Event) error) func(context.Context, json.RawMessage) (string, error) {
	return func(ctx context.Context, raw json.RawMessage) (string, error) {
		var req struct {
			Index       *int
			Annotations *grader.PDFAnnotations
		}
		if err := json.Unmarshal(raw, &req); err != nil || req.Index == nil || *req.Index < 0 || *req.Index >= len(hw.Questions) || req.Annotations == nil {
			return "", errors.New("provide a rubric index and an array of annotations")
		}
		g := grader.Grade{Index: *req.Index, Annotations: *req.Annotations}
		if err := sources.resolve(ctx, &g, hw.Questions[g.Index].TotalPoints, true); err != nil {
			return "", err
		}
		if events != nil {
			if err := events(Event{Kind: EventAnnotation, Grade: g}); err != nil {
				return "", err
			}
		}
		drawn[g.Index] = g.Annotations
		return fmt.Sprintf("Drew %d answer marks for Q%d", len(g.Annotations), g.Index+1), nil
	}
}

func (sources annotationSources) locate(ctx context.Context, mark *grader.PDFAnnotation) error {
	source, ok := sources[mark.File]
	if !ok {
		return errors.New("choose an examined submission file that supports annotations")
	}
	mark.Part, mark.Note = strings.TrimSpace(mark.Part), strings.TrimSpace(mark.Note)
	if mark.Note == "" {
		return errors.New("include feedback specific to the marked answer")
	}
	if source.pdf == nil {
		return mark.AnchorText(source.text)
	}
	doc := source.pdf
	if mark.TextStart != nil || mark.Page < 1 || mark.Page > len(doc.images) {
		return errors.New("choose an examined submission PDF page")
	}
	if mark.Bounds != nil && !mark.Bounds.Valid() {
		return errors.New("bounds must be a nonempty rectangle inside the displayed page")
	}
	mark.Quote = strings.TrimSpace(mark.Quote)
	if mark.Quote != "" {
		words, ok := doc.pages[mark.Page]
		if !ok {
			words = doc.pageWords(ctx, mark.Page)
			doc.pages[mark.Page] = words
		}
		if box := locateQuote(words, mark.Quote, mark.Bounds); box != nil {
			mark.Bounds = box
		}
	}
	if mark.Bounds == nil {
		return errors.New("the quote could not be located uniquely; provide a distinctive quote or the answer's visual bounds")
	}
	return nil
}

// Poppler reports word positions in display orientation. Its TSV page size can
// be unrotated, so use the actual image orientation to normalize the coordinates.
func (doc *pdfEvidence) pageWords(ctx context.Context, page int) []pdfWord {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	p := strconv.Itoa(page)
	out, err := exec.CommandContext(ctx, "pdftotext", "-cropbox", "-tsv", "-f", p, "-l", p, "-enc", "UTF-8", doc.source, "-").Output()
	if err != nil {
		return nil
	}
	image, err := os.Open(doc.images[page-1])
	if err != nil {
		return nil
	}
	defer image.Close()
	size, err := jpeg.DecodeConfig(image)
	if err != nil {
		return nil
	}
	var words []pdfWord
	var width, height float64
	for line := range strings.SplitSeq(string(out), "\n") {
		f := strings.SplitN(line, "\t", 12)
		if len(f) != 12 || (f[0] != "1" && f[0] != "5") {
			continue
		}
		x, ex := strconv.ParseFloat(f[6], 64)
		y, ey := strconv.ParseFloat(f[7], 64)
		w, ew := strconv.ParseFloat(f[8], 64)
		h, eh := strconv.ParseFloat(f[9], 64)
		if ex != nil || ey != nil || ew != nil || eh != nil {
			continue
		}
		if f[0] == "1" {
			width, height = w, h
			if (size.Width > size.Height) != (width > height) {
				width, height = height, width
			}
			continue
		}
		if width <= 0 || height <= 0 {
			continue
		}
		box := grader.PDFBounds{Left: max(0, x/width), Top: max(0, y/height), Right: min(1, (x+w)/width), Bottom: min(1, (y+h)/height)}
		if word := normalizedQuote(f[11]); word != "" && box.Valid() {
			words = append(words, pdfWord{word, box})
		}
	}
	return words
}

func normalizedQuote(text string) string { return strings.Join(strings.Fields(text), "") }

func locateQuote(words []pdfWord, quote string, hint *grader.PDFBounds) *grader.PDFBounds {
	needle := normalizedQuote(quote)
	if needle == "" {
		return nil
	}
	var candidates []grader.PDFBounds
	for i, first := range words {
		remaining, box := needle, first.box
		for _, w := range words[i:] {
			rest, ok := strings.CutPrefix(remaining, w.text)
			if !ok {
				break
			}
			box.Left, box.Top = min(box.Left, w.box.Left), min(box.Top, w.box.Top)
			box.Right, box.Bottom = max(box.Right, w.box.Right), max(box.Bottom, w.box.Bottom)
			remaining = rest
			if remaining == "" {
				candidates = append(candidates, box)
				break
			}
		}
	}
	if len(candidates) == 1 {
		return &candidates[0]
	}
	// A visual hint can identify a repeated phrase if it overlaps just one instance.
	var match *grader.PDFBounds
	if hint != nil {
		for i, b := range candidates {
			if b.Left < hint.Right && hint.Left < b.Right && b.Top < hint.Bottom && hint.Top < b.Bottom {
				if match != nil {
					return nil
				}
				match = &candidates[i]
			}
		}
	}
	return match
}

// Invalid live calls can be corrected by the agent. In the final report keep
// every located mark while retaining the numerical assessment if a mark fails.
func (sources annotationSources) resolve(ctx context.Context, g *grader.Grade, possible float64, strict bool) error {
	marks := make(grader.PDFAnnotations, 0, len(g.Annotations))
	var allocated float64
	for _, mark := range g.Annotations {
		if err := sources.locate(ctx, &mark); err != nil {
			if strict {
				return fmt.Errorf("annotation %q: %w", mark.Part, err)
			}
			continue
		}
		if d := mark.Deducted; d != nil {
			if math.IsNaN(*d) || *d < 0 || allocated+*d > possible-g.Score+1e-8 {
				if strict {
					return errors.New("subpart deductions exceed the question deduction or are negative")
				}
				mark.Deducted = nil
			} else {
				allocated += *d
			}
		}
		marks = append(marks, mark)
	}
	g.Annotations = marks
	return nil
}
