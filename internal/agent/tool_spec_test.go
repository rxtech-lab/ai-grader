package agent

import (
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/repository"
	"github.com/sirily11/ai-grader/internal/runner"
)

// Codex rejects thread/start when dynamic tools mix the canonical format
// (with "type": "function") and the legacy format (without it).
func TestDynamicToolSpecsUseCanonicalFormat(t *testing.T) {
	hw := grader.Homework{Questions: []grader.Question{{Title: "Q", TotalPoints: 5}}}
	specs := map[string]map[string]any{
		"drawPDF":       drawPDFSpec(1),
		"repository":    repository.Reader{}.Spec(),
		"runner":        runner.Spec(),
		"beginQuestion": beginQuestionSpec(1),
		"questionGrade": questionGradeSpec(hw),
	}
	for name, spec := range specs {
		if spec["type"] != "function" {
			t.Errorf("%s spec type = %v, want function", name, spec["type"])
		}
	}
}
