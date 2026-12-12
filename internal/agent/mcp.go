package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCPTools exposes the private server's tools to one local agent turn.
func MCPTools(ctx context.Context, server *mcp.Server, excludeDestructive bool, allowedDestructive ...string) (tools []ChatTool, close func(), err error) {
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		return nil, nil, err
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "ai-grader", Version: "1"}, nil)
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
		if excludeDestructive && tool.Annotations != nil && tool.Annotations.DestructiveHint != nil &&
			*tool.Annotations.DestructiveHint && !slices.Contains(allowedDestructive, tool.Name) {
			continue
		}
		schema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			close()
			return nil, nil, err
		}
		name := tool.Name
		tools = append(tools, ChatTool{Name: name, Description: tool.Description, InputSchema: schema,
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
