package agent

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ACPAuthMethod describes an authentication method advertised by an ACP agent.
type ACPAuthMethod struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Description  string            `json:"description,omitempty"`
	Kind         string            `json:"kind,omitempty"` // oauth, api_key, terminal, adc, agent
	EnvVar       string            `json:"envVar,omitempty"`
	Meta         json.RawMessage   `json:"_meta,omitempty"`
	TerminalCmd  string            `json:"-"`
	TerminalArgs []string          `json:"-"`
	TerminalEnv  map[string]string `json:"-"`
}

type acpCapabilities struct {
	LoadSession        bool `json:"loadSession"`
	PromptCapabilities struct {
		Image           bool `json:"image"`
		Audio           bool `json:"audio"`
		EmbeddedContext bool `json:"embeddedContext"`
	} `json:"promptCapabilities"`
	MCPCapabilities struct {
		HTTP bool `json:"http"`
		SSE  bool `json:"sse"`
	} `json:"mcpCapabilities"`
	MCPCapabilitiesSnake struct {
		HTTP bool `json:"http"`
		SSE  bool `json:"sse"`
	} `json:"mcp_capabilities"`
	Auth struct {
		Logout json.RawMessage `json:"logout"`
	} `json:"auth"`
}

func (c acpCapabilities) supportsHTTPMCP() bool {
	return c.MCPCapabilities.HTTP || c.MCPCapabilitiesSnake.HTTP
}

func (c acpCapabilities) supportsLogout() bool {
	return len(c.Auth.Logout) > 0 && string(c.Auth.Logout) != "null"
}

type acpInitResult struct {
	ProtocolVersion   int             `json:"protocolVersion"`
	AgentCapabilities acpCapabilities `json:"agentCapabilities"`
	AgentInfo         struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"agentInfo"`
	AuthMethods []ACPAuthMethod `json:"authMethods"`
}

type acpConfigOptionValue struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type acpConfigOption struct {
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Type         string                 `json:"type"`
	Category     string                 `json:"category"`
	CurrentValue string                 `json:"currentValue"`
	Options      []acpConfigOptionValue `json:"options"`
}

type acpLegacyModels struct {
	CurrentModelID  string `json:"currentModelId"`
	AvailableModels []struct {
		ModelID     string `json:"modelId"`
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
	} `json:"availableModels"`
}

type acpSessionResult struct {
	SessionID     string            `json:"sessionId"`
	ConfigOptions []acpConfigOption `json:"configOptions"`
	Models        *acpLegacyModels  `json:"models,omitempty"`
}

type acpContentBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type acpActivityTool struct {
	label, detail string
}

type acpMCPHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type acpMCPServer struct {
	Type    string         `json:"type"`
	Name    string         `json:"name"`
	URL     string         `json:"url"`
	Headers []acpMCPHeader `json:"headers,omitempty"`
}

// ACPLaunchSpec describes the executable, arguments, environment, and working
// directory used to launch an ACP client process.
type ACPLaunchSpec struct {
	Command string
	Args    []string
	Env     map[string]string
	Dir     string
}

type acpConn struct {
	ctx        context.Context
	cancel     context.CancelFunc
	cmd        *exec.Cmd
	in         io.WriteCloser
	out        io.ReadCloser
	writeMu    sync.Mutex
	encode     *json.Encoder
	scan       *bufio.Scanner
	stderr     *tailBuffer
	id         int
	initResult acpInitResult
	events     func(Event) error
	toolPrefix string
	activeTool map[string]acpActivityTool
	textBuf    strings.Builder
	sessionID  string
	grading    bool
}

func startACPConn(ctx context.Context, spec ACPLaunchSpec) (*acpConn, error) {
	childCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(childCtx, spec.Command, spec.Args...)
	if spec.Dir != "" {
		cmd.Dir = spec.Dir
	}
	cmd.WaitDelay = 2 * time.Second
	if len(spec.Env) > 0 {
		env := cmd.Environ()
		for k, v := range spec.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		cancel()
		return nil, err
	}
	stderr := new(tailBuffer)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		in.Close()
		out.Close()
		cancel()
		return nil, fmt.Errorf("start ACP client %s: %w", spec.Command, err)
	}
	conn := &acpConn{
		ctx:        ctx,
		cancel:     cancel,
		cmd:        cmd,
		in:         in,
		out:        out,
		encode:     json.NewEncoder(in),
		scan:       bufio.NewScanner(out),
		stderr:     stderr,
		activeTool: map[string]acpActivityTool{},
	}
	conn.scan.Buffer(make([]byte, 64<<10), 16<<20)
	stopReading := context.AfterFunc(ctx, func() {
		if conn.sessionID != "" {
			_ = conn.send(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/cancel",
				"params":  map[string]string{"sessionId": conn.sessionID},
			})
		}
		out.Close()
	})
	go func() {
		<-childCtx.Done()
		stopReading()
	}()
	if err := conn.initialize(); err != nil {
		conn.close()
		return nil, err
	}
	return conn, nil
}

func (c *acpConn) close() {
	c.in.Close()
	c.cancel()
	c.out.Close()
	_ = c.cmd.Wait()
}

func (c *acpConn) send(payload any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.encode.Encode(payload)
}

func (c *acpConn) next() (rpcMessage, error) {
	for c.scan.Scan() {
		line := strings.TrimSpace(c.scan.Text())
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var msg rpcMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}
		return msg, nil
	}
	if err := c.scan.Err(); err != nil {
		return rpcMessage{}, err
	}
	return rpcMessage{}, io.EOF
}

func (c *acpConn) call(method string, params any, dest any) error {
	c.id++
	reqID := strconv.Itoa(c.id)
	req := map[string]any{"jsonrpc": "2.0", "id": c.id, "method": method}
	if params != nil {
		req["params"] = params
	}
	if err := c.send(req); err != nil {
		return err
	}
	for {
		msg, err := c.next()
		if err != nil {
			if c.ctx.Err() != nil {
				return c.ctx.Err()
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				detail := strings.TrimSpace(string(c.stderr.data))
				if detail != "" {
					return fmt.Errorf("ACP %s closed: %s", method, detail)
				}
				return fmt.Errorf("ACP %s closed the connection", method)
			}
			return err
		}
		if msg.Method != "" {
			if msg.ID != nil {
				if err := c.handleRequest(msg); err != nil {
					return err
				}
			} else if msg.Method == "session/update" {
				if err := c.handleUpdate(msg.Params); err != nil {
					return err
				}
			}
			continue
		}
		if strings.Trim(string(msg.ID), `"`) != reqID {
			continue
		}
		if msg.Error != nil {
			return fmt.Errorf("ACP %s: %s (%d)", method, msg.Error.Message, msg.Error.Code)
		}
		if dest == nil || len(msg.Result) == 0 || string(msg.Result) == "null" {
			return nil
		}
		return json.Unmarshal(msg.Result, dest)
	}
}

func (c *acpConn) initialize() error {
	params := map[string]any{
		"protocolVersion": 1,
		"clientCapabilities": map[string]any{
			"fs":       map[string]bool{"readTextFile": false, "writeTextFile": false},
			"terminal": false,
		},
		"clientInfo": map[string]string{
			"name":    "ai-grader",
			"title":   "AI Grader",
			"version": "1.0.0",
		},
	}
	var result acpInitResult
	if err := c.call("initialize", params, &result); err != nil {
		return err
	}
	for i := range result.AuthMethods {
		classifyAuthMethod(&result.AuthMethods[i])
	}
	c.initResult = result
	return nil
}

func classifyAuthMethod(m *ACPAuthMethod) {
	id := strings.ToLower(m.ID)
	name := strings.ToLower(m.Name)
	if len(m.Meta) > 0 {
		var meta map[string]json.RawMessage
		if json.Unmarshal(m.Meta, &meta) == nil {
			if raw, ok := meta["terminal-auth"]; ok {
				var term struct {
					Command string            `json:"command"`
					Args    []string          `json:"args"`
					Env     map[string]string `json:"env"`
				}
				if json.Unmarshal(raw, &term) == nil && term.Command != "" {
					m.Kind = "terminal"
					m.TerminalCmd = term.Command
					m.TerminalArgs = term.Args
					m.TerminalEnv = term.Env
					return
				}
			}
			if raw, ok := meta["env-var"]; ok {
				var envMeta struct {
					Name string `json:"name"`
				}
				if json.Unmarshal(raw, &envMeta) == nil && envMeta.Name != "" {
					m.Kind = "api_key"
					m.EnvVar = envMeta.Name
					return
				}
			}
		}
	}
	switch {
	case strings.Contains(id, "oauth") || strings.Contains(name, "google") && !strings.Contains(id, "key") && !strings.Contains(id, "platform"):
		m.Kind = "oauth"
	case strings.Contains(id, "api-key") || strings.Contains(id, "api_key") || strings.Contains(name, "api key"):
		m.Kind = "api_key"
		if strings.Contains(id, "gemini") {
			m.EnvVar = "GEMINI_API_KEY"
		} else if strings.Contains(id, "anthropic") || strings.Contains(id, "claude") {
			m.EnvVar = "ANTHROPIC_API_KEY"
		} else if strings.Contains(id, "openai") {
			m.EnvVar = "OPENAI_API_KEY"
		}
	case strings.Contains(id, "agent-platform") || strings.Contains(id, "vertex"):
		m.Kind = "adc"
	default:
		m.Kind = "agent"
	}
}

func (c *acpConn) newSession(cwd string, servers []acpMCPServer) (acpSessionResult, error) {
	if servers == nil {
		servers = []acpMCPServer{}
	}
	var result acpSessionResult
	err := c.call("session/new", map[string]any{
		"cwd":        cwd,
		"mcpServers": servers,
	}, &result)
	if err != nil {
		return acpSessionResult{}, err
	}
	if result.SessionID == "" {
		return acpSessionResult{}, errors.New("ACP agent returned no session ID")
	}
	c.sessionID = result.SessionID
	return result, nil
}

func (c *acpConn) selectModel(sess acpSessionResult, modelID string) error {
	if modelID == "" {
		return nil
	}
	for _, opt := range sess.ConfigOptions {
		if opt.Category == "model" || opt.ID == "model" {
			if opt.CurrentValue == modelID {
				return nil
			}
			return c.call("session/set_config_option", map[string]any{
				"sessionId": sess.SessionID,
				"configId":  opt.ID,
				"value":     modelID,
			}, nil)
		}
	}
	if sess.Models != nil {
		if sess.Models.CurrentModelID == modelID {
			return nil
		}
		return c.call("session/set_model", map[string]any{
			"sessionId": sess.SessionID,
			"modelId":   modelID,
		}, nil)
	}
	return nil
}

func (c *acpConn) prompt(blocks []acpContentBlock) (string, error) {
	c.textBuf.Reset()
	var result struct {
		StopReason string `json:"stopReason"`
	}
	err := c.call("session/prompt", map[string]any{
		"sessionId": c.sessionID,
		"prompt":    blocks,
	}, &result)
	if err != nil {
		return "", err
	}
	return c.textBuf.String(), nil
}

func (c *acpConn) handleRequest(msg rpcMessage) error {
	if msg.Method == "session/request_permission" {
		return c.handlePermission(msg)
	}
	return c.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      msg.ID,
		"error":   map[string]any{"code": -32601, "message": "AI Grader does not support " + msg.Method},
	})
}

func (c *acpConn) handlePermission(msg rpcMessage) error {
	var params struct {
		SessionID string `json:"sessionId"`
		ToolCall  struct {
			Title string `json:"title"`
			Kind  string `json:"kind"`
		} `json:"toolCall"`
		Options []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	_ = json.Unmarshal(msg.Params, &params)
	grading := c.grading && c.sessionID != "" && params.SessionID == c.sessionID
	// Grading agents can use their provider's native tools as well as Grader MCP tools.
	allow := true
	lowerKind := strings.ToLower(params.ToolCall.Kind)
	if !grading && (lowerKind == "delete" || lowerKind == "edit" || lowerKind == "execute") {
		// Allow our own grading/gradebook MCP calls; reject host shell/file mutations.
		lowerTitle := strings.ToLower(params.ToolCall.Title)
		allow = strings.Contains(lowerTitle, "gradebook") || strings.Contains(lowerTitle, "grading") ||
			strings.Contains(lowerTitle, "record_question_grade") || strings.Contains(lowerTitle, "begin_question") ||
			strings.Contains(lowerTitle, "draw_pdf") || strings.Contains(lowerTitle, "show_student_marks") ||
			strings.Contains(lowerTitle, "run_grading_code") || strings.Contains(lowerTitle, "read_submitted_repository")
	}
	chosen := ""
	if allow {
		for _, opt := range params.Options {
			if opt.Kind == "allow_once" {
				chosen = opt.OptionID
				break
			}
			if opt.Kind == "allow_always" && chosen == "" {
				chosen = opt.OptionID
			}
		}
		if chosen == "" && !grading && len(params.Options) > 0 {
			chosen = params.Options[0].OptionID
		}
	} else {
		for _, opt := range params.Options {
			if opt.Kind == "reject_once" || opt.Kind == "reject_always" {
				chosen = opt.OptionID
				break
			}
		}
	}
	var outcome map[string]any
	if chosen != "" {
		outcome = map[string]any{"outcome": "selected", "optionId": chosen}
	} else {
		outcome = map[string]any{"outcome": "cancelled"}
	}
	return c.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      msg.ID,
		"result":  map[string]any{"outcome": outcome},
	})
}

func (c *acpConn) handleUpdate(raw json.RawMessage) error {
	var envelope struct {
		SessionID string `json:"sessionId"`
		Update    struct {
			SessionUpdate string          `json:"sessionUpdate"`
			ToolCallID    string          `json:"toolCallId"`
			Title         string          `json:"title"`
			Status        string          `json:"status"`
			Content       json.RawMessage `json:"content"`
		} `json:"update"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil
	}
	u := envelope.Update
	switch u.SessionUpdate {
	case "agent_message_chunk", "agent_thought_chunk":
		var content acpContentBlock
		if json.Unmarshal(u.Content, &content) != nil {
			return nil
		}
		if u.SessionUpdate == "agent_thought_chunk" {
			if c.events != nil && content.Text != "" {
				return c.events(Event{Kind: EventReasoning, ItemID: "thought", Text: content.Text})
			}
		} else if content.Type == "" || content.Type == "text" {
			c.textBuf.WriteString(content.Text)
			if c.events != nil && content.Text != "" {
				return c.events(Event{Kind: EventMessage, Text: content.Text})
			}
		}
	case "tool_call", "tool_call_update":
		if c.events == nil || u.ToolCallID == "" {
			return nil
		}
		tool := c.activeTool[u.ToolCallID]
		if tool.label == "" {
			tool.label = strings.TrimSpace(u.Title)
		}
		if tool.label == "" {
			if u.SessionUpdate == "tool_call_update" {
				return nil
			}
			tool.label = "Using tool"
		}
		if detail := acpToolText(u.Content); detail != "" {
			tool.detail = detail
		}
		status := mapACPToolStatus(u.Status)
		event := Event{Kind: EventTool, ItemID: u.ToolCallID, Text: tool.label, ToolStatus: status}
		if status == "failed" {
			event.ToolError = tool.detail
		}
		if status == "succeeded" || status == "failed" {
			delete(c.activeTool, u.ToolCallID)
		} else {
			c.activeTool[u.ToolCallID] = tool
		}
		return c.events(event)
	}
	return nil
}

func acpToolText(raw json.RawMessage) string {
	var blocks []struct {
		Type    string          `json:"type"`
		Content acpContentBlock `json:"content"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var text []string
	for _, block := range blocks {
		if block.Type == "content" && block.Content.Type == "text" {
			if value := strings.TrimSpace(block.Content.Text); value != "" {
				text = append(text, value)
			}
		}
	}
	return strings.Join(text, "\n\n")
}

func mapACPToolStatus(status string) string {
	switch strings.ToLower(status) {
	case "completed", "done", "succeeded":
		return "succeeded"
	case "failed", "error", "cancelled", "canceled":
		return "failed"
	default:
		return "running"
	}
}

func extractModelsFromSession(sess acpSessionResult) []Model {
	var models []Model
	for _, opt := range sess.ConfigOptions {
		if opt.Category == "model" || opt.ID == "model" {
			for _, v := range opt.Options {
				if v.Value != "" {
					name := v.Name
					if name == "" {
						name = v.Value
					}
					models = append(models, Model{ID: v.Value, Name: name})
				}
			}
			return models
		}
	}
	if sess.Models != nil {
		for _, m := range sess.Models.AvailableModels {
			if m.ModelID != "" {
				name := m.Name
				if name == "" {
					name = m.ModelID
				}
				models = append(models, Model{ID: m.ModelID, Name: name})
			}
		}
	}
	return models
}

// startLocalMCP starts a per-turn loopback Streamable HTTP MCP server exposing
// the provided tools with a random Bearer token.
func startLocalMCP(ctx context.Context, name string, tools []ChatTool) (acpMCPServer, func(), error) {
	server := mcp.NewServer(&mcp.Implementation{Name: "ai-grader-" + name, Version: "1"}, nil)
	for _, tool := range tools {
		t := tool
		server.AddTool(&mcp.Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema},
			func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				result, err := t.Call(ctx, req.Params.Arguments)
				if err != nil {
					return nil, err
				}
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: result}}}, nil
			})
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return acpMCPServer{}, nil, err
	}
	auth := "Bearer " + rand.Text()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(auth)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		handler.ServeHTTP(w, r)
	})
	httpServer := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	go httpServer.Serve(listener)
	srv := acpMCPServer{
		Type: "http",
		Name: name,
		URL:  "http://" + listener.Addr().String() + "/mcp",
		Headers: []acpMCPHeader{
			{Name: "Authorization", Value: auth},
		},
	}
	return srv, func() { httpServer.Close(); listener.Close() }, nil
}
