package gradebookmcp

import (
	"context"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

// HomeworkUpdater saves a rubric without resetting grades.
type HomeworkUpdater func(ctx context.Context, current, revised grader.Homework) error

// ChatTools exposes non-destructive gradebook tools and guarded rubric edits.
// Call close when the chat turn ends.
func ChatTools(ctx context.Context, db *storage.Store, workspace string) (tools []agent.ChatTool, close func(), err error) {
	return ChatToolsWithUpdater(ctx, db, workspace, db.UpdateHomework)
}

// ChatToolsWithUpdater lets the app coordinate edits with live grading sessions.
func ChatToolsWithUpdater(ctx context.Context, db *storage.Store, workspace string, update HomeworkUpdater) ([]agent.ChatTool, func(), error) {
	return agent.MCPTools(ctx, newServer(db, workspace, update), true, agent.UpdateHomeworkToolName)
}
