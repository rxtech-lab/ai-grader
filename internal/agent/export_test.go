package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/roster"
)

func TestCodexRefinesExport(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(bin, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CASE", "export")
	catalog := export.Catalog{{
		Class:     roster.Summary{ID: 4, CourseNumber: "MSBD5016", Year: 2027, Term: roster.Fall},
		Homeworks: []export.Assignment{{ID: "fall-hw2", RubricID: "HW2", Title: "Homework 2", Max: 30}},
	}}
	req := ExportRequest{
		Model: "fixture-model", Catalog: catalog, Draft: export.Plan{Sheet: export.Sheet{ClassIDs: []int64{4}}},
		Messages: []ExportMessage{
			{Role: "user", Text: "Export the 2027 Fall class grades"},
			{Role: "assistant", Text: "I found MSBD5016"},
			{Role: "user", Text: "Keep the class, but normalize HW2 to 10"},
		},
	}
	reply, err := (Codex{Binary: bin}).PlanExport(t.Context(), req)
	changes := []export.Normalization{{HomeworkID: "fall-hw2", Max: 10}}
	if err != nil || reply.Plan == nil || !reflect.DeepEqual(reply.Plan.ClassIDs, req.Draft.ClassIDs) || !reflect.DeepEqual(reply.Plan.Normalize, changes) {
		t.Fatalf("refinement: %+v, %v", reply, err)
	}
	clarify, err := parseExportReply(`{"message":"Which term?","ready":false}`, catalog)
	if err != nil || clarify.Message != "Which term?" || clarify.Plan != nil {
		t.Fatalf("clarification: %+v, %v", clarify, err)
	}
	if _, err := parseExportReply(`{"message":"Done","ready":true,"plan":{"classIds":[4],"normalize":[{"homeworkId":"spring-hw2","max":10}]}}`, catalog); err == nil {
		t.Fatal("accepted a normalization outside the selected offering")
	}
}

func TestExportPlanSchemaRequiresEveryProperty(t *testing.T) {
	var schema struct {
		Properties struct {
			Plan struct {
				Required   []string
				Properties map[string]struct {
					Items struct {
						Required   []string
						Properties map[string]json.RawMessage
					}
				}
			}
		}
	}
	if err := json.Unmarshal([]byte(exportPlanSchema), &schema); err != nil {
		t.Fatal(err)
	}
	plan := schema.Properties.Plan
	sheet := plan.Properties["sheets"].Items
	if len(plan.Required) != len(plan.Properties) || len(sheet.Required) != len(sheet.Properties) || len(sheet.Properties) != len(plan.Properties)-1 {
		t.Fatalf("plan %v sheet %v", plan.Required, sheet.Required)
	}
}
