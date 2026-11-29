package gradebookmcp

import (
	"context"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/storage"
)

// ChatTools connects an in-process MCP client to the gradebook server and
// exposes its non-destructive tools to the local chat agent. Call close when
// the chat turn ends.
func ChatTools(ctx context.Context, db *storage.Store, workspace string) (tools []agent.ChatTool, close func(), err error) {
	return agent.MCPTools(ctx, newServer(db, workspace), true)
}
