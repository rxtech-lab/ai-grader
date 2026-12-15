package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/export"
)

// marksTable is a titled plan. The desktop app builds the table it describes.
type marksTable struct {
	Title string      `json:"title" jsonschema:"Short heading for the table, such as Full marks in Homework 2"`
	Plan  export.Plan `json:"plan"`
}

// marksTools lets the assistant show tables of student marks. Each valid table goes to show.
func (s *Server) marksTools(show func(marksTable)) ([]agent.ChatTool, error) {
	schema, err := jsonschema.For[marksTable](nil)
	if err != nil {
		return nil, err
	}
	input, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	return []agent.ChatTool{
		{Name: "export_catalog", Description: "List the class and homework IDs accepted by " + agent.MarksToolName + ". Use the exact IDs returned here.", InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			Call: func(ctx context.Context, _ json.RawMessage) (string, error) {
				catalog, err := s.db.ExportCatalog(ctx)
				if err != nil {
					return "", err
				}
				data, err := json.Marshal(catalog)
				return string(data), err
			}},
		{Name: agent.MarksToolName, Description: "Show the instructor a table of student marks in the chat, with a menu to export it as CSV, Excel or PDF. Select classes and homework from export_catalog. Empty homeworkIds selects all. For rosters use rosterOnly. Apply filters to individual homework entries, all conditions by default or any with matchAny. Use percent for percentages and score for marks; full marks is percent gte 100. Normalize only when asked to rescale marks. " +
			"Customize the layout only when asked: rows=students gives one row per student with a column per homework (a gradebook grid), columns picks and orders the columns and renames headers, sort orders rows, and limit keeps the first N rows, such as the top 5. " +
			"For several tables in one Excel workbook, such as one sheet per class or per homework, describe the first sheet in plan and the others in plan.sheets, naming each sheet. CSV exports one sheet at a time. " +
			"When refining an earlier table, start from exportDraft in the context. Ask for clarification if the selection is ambiguous. Returns summary statistics for your reply.", InputSchema: input,
			Call: func(ctx context.Context, raw json.RawMessage) (string, error) {
				var table marksTable
				decoder := json.NewDecoder(bytes.NewReader(raw))
				decoder.DisallowUnknownFields()
				if err := decoder.Decode(&table); err != nil {
					return "", err
				}
				book, err := s.db.BuildExport(ctx, table.Plan)
				if err != nil {
					return "", err
				}
				show(table)
				summaries := make([]marksSummary, len(book))
				for i, report := range book {
					summaries[i] = summarize(report)
				}
				if len(summaries) == 1 {
					summaries[0].Sheet = ""
					data, err := json.Marshal(summaries[0])
					return string(data), err
				}
				data, err := json.Marshal(map[string]any{"sheets": summaries})
				return string(data), err
			}},
	}, nil
}

type marksSummary struct {
	Sheet string `json:"sheet,omitempty"`
	// Rows counts the rows written, which group entries by student in a students layout.
	Rows      int `json:"rows"`
	Scored    int `json:"scored"`
	FullMarks int `json:"fullMarks"`
	// Percentages keep assignments with different maximums comparable.
	AveragePercent *float64 `json:"averagePercent,omitempty"`
	LowestPercent  *float64 `json:"lowestPercent,omitempty"`
	HighestPercent *float64 `json:"highestPercent,omitempty"`
}

func summarize(report export.Report) marksSummary {
	out := marksSummary{Sheet: report.Name, Rows: len(report.Table()) - 1}
	var sum, low, high float64
	for _, row := range report.Rows {
		if row.Score == nil || row.Max <= 0 {
			continue
		}
		percent := *row.Score * 100 / row.Max
		if out.Scored == 0 {
			low, high = percent, percent
		}
		low, high = min(low, percent), max(high, percent)
		sum += percent
		out.Scored++
		if percent >= 100 {
			out.FullMarks++
		}
	}
	if out.Scored > 0 {
		average := sum / float64(out.Scored)
		out.AveragePercent, out.LowestPercent, out.HighestPercent = &average, &low, &high
	}
	return out
}

// marksPreview returns the rows to display and the files to save from one
// database snapshot, so an export always matches the table on screen. The
// workbook holds every sheet; each sheet carries its own CSV.
func (s *Server) marksPreview(r *http.Request, in struct {
	Plan export.Plan `json:"plan"`
}) (any, error) {
	book, err := s.db.BuildExport(r.Context(), in.Plan)
	if err != nil {
		return nil, err
	}
	report := reportOf(book)
	files := make(map[string][]byte, 2)
	for i, sheet := range book {
		var file bytes.Buffer
		if err := export.StreamCSV(&file, sheet); err != nil {
			return nil, err
		}
		report.Sheets[i].CSV = file.Bytes()
	}
	files["csv"] = report.Sheets[0].CSV
	var file bytes.Buffer
	if err := export.StreamReport(&file, "xlsx", book); err != nil {
		return nil, err
	}
	files["xlsx"] = file.Bytes()
	return map[string]any{"report": report, "files": files}, nil
}
