package web

import (
	"testing"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
)

func TestApplyEventTracksToolStatus(t *testing.T) {
	j := &job{grades: map[int]grader.Grade{}, drawings: map[int]grader.PDFAnnotations{}}
	hw := grader.Homework{}
	applyEvent(j, hw, "", agent.Event{Kind: agent.EventTool, ItemID: "a", Text: "Using run code", ToolStatus: "running"})
	applyEvent(j, hw, "", agent.Event{Kind: agent.EventTool, ItemID: "b", Text: "Using run code", ToolStatus: "running"})
	applyEvent(j, hw, "", agent.Event{
		Kind: agent.EventTool, ItemID: "a", Text: "Using run code", ToolStatus: "failed", ToolError: "Command exited with status 1",
	})
	if len(j.log) != 2 {
		t.Fatalf("log %+v", j.log)
	}
	if j.log[0].Kind != "tool" || j.log[0].Status != "failed" || j.log[1].Status != "running" {
		t.Fatalf("statuses %+v", j.log)
	}
	if j.log[0].ToolError != "Command exited with status 1" || j.log[1].ToolError != "" {
		t.Fatalf("tool errors %+v", j.log)
	}
	settleTools(j, false)
	if j.log[0].Status != "failed" || j.log[1].Status != "canceled" {
		t.Fatalf("settled %+v", j.log)
	}
}
