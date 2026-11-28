package gradebookmcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/storage"
)

// ChatTools connects an in-process MCP client to the gradebook server and
// exposes its non-destructive tools to the local chat agent. Call close when
// the chat turn ends.
func ChatTools(ctx context.Context, db *storage.Store, workspace string) (tools []agent.ChatTool, close func(), err error) {
	server := newServer(db, workspace)
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		return nil, nil, err
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "ai-grader-chat", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		serverSession.Close()
		return nil, nil, err
	}
	close = func() {
		session.Close()
		serverSession.Close()
	}
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		close()
		return nil, nil, err
	}
	for _, tool := range list.Tools {
		if tool.Annotations != nil && tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint {
			continue
		}
		schema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			close()
			return nil, nil, err
		}
		name := tool.Name
		tools = append(tools, agent.ChatTool{Name: name, Description: tool.Description, InputSchema: schema,
			Call: func(ctx context.Context, args json.RawMessage) (string, error) {
				var arguments map[string]any
				if len(args) > 0 && string(args) != "null" {
					if err := json.Unmarshal(args, &arguments); err != nil {
						return "", err
					}
				}
				result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
				if err != nil {
					return "", err
				}
				var text []string
				for _, content := range result.Content {
					if t, ok := content.(*mcp.TextContent); ok {
						text = append(text, t.Text)
					}
				}
				if len(text) == 0 && result.StructuredContent != nil {
					data, _ := json.Marshal(result.StructuredContent)
					text = append(text, string(data))
				}
				output := strings.Join(text, "\n")
				if result.IsError {
					return "", errors.New(output)
				}
				return output, nil
			}})
	}
	return tools, close, nil
}
