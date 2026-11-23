package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
)

type rpcMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int
		Message string
	} `json:"error"`
}

type gradingTool struct {
	label string
	call  func(context.Context, json.RawMessage) (string, error)
}

type session struct {
	ctx              context.Context
	encode           *json.Encoder
	scan             *bufio.Scanner
	id               int
	threadID, turnID string
	tools            map[string]gradingTool
	progress         func(string)
	early            []rpcMessage
}

func (s *session) next() (rpcMessage, error) {
	var m rpcMessage
	if !s.scan.Scan() {
		if err := s.scan.Err(); err != nil {
			return m, err
		}
		return m, io.EOF
	}
	if err := json.Unmarshal(s.scan.Bytes(), &m); err != nil {
		return m, fmt.Errorf("invalid Codex protocol message: %w", err)
	}
	return m, nil
}

func (s *session) call(method string, params any, dest any) error {
	s.id++
	if err := s.encode.Encode(map[string]any{"id": s.id, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		m, err := s.next()
		if err != nil {
			return err
		}
		if m.Method != "" {
			if m.ID != nil {
				if err = s.reply(m); err != nil {
					return err
				}
			} else if method == "turn/start" {
				// Notifications can arrive before the response with the turn ID.
				s.early = append(s.early, m)
			}
			continue
		}
		if string(m.ID) != strconv.Itoa(s.id) {
			return fmt.Errorf("unexpected Codex response ID %s during %s", m.ID, method)
		}
		if m.Error != nil {
			return fmt.Errorf("Codex %s: %s (%d)", method, m.Error.Message, m.Error.Code)
		}
		if dest == nil {
			return nil
		}
		return json.Unmarshal(m.Result, dest)
	}
}

func (s *session) reply(m rpcMessage) error {
	if m.Method != "item/tool/call" {
		return s.encode.Encode(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "Grader does not support this request"}})
	}
	var p struct {
		ThreadID, TurnID, Tool string
		Arguments              json.RawMessage
	}
	err := json.Unmarshal(m.Params, &p)
	tool, allowed := s.tools[p.Tool]
	if err == nil && (!allowed || s.turnID == "" || p.ThreadID != s.threadID || p.TurnID != s.turnID) {
		err = errors.New("grading tool unavailable for this turn")
	}
	var output string
	if err == nil {
		s.progress(tool.label)
		output, err = tool.call(s.ctx, p.Arguments)
	}
	if err != nil {
		output = strings.TrimSpace(output + "\n" + err.Error())
	}
	return s.encode.Encode(map[string]any{"id": m.ID, "result": map[string]any{"success": err == nil, "contentItems": []map[string]string{{"type": "inputText", "text": output}}}})
}

type item struct{ Type, Phase, Text string }
type turnEvent struct {
	ThreadID, TurnID string
	Item             item
	Turn             struct {
		ID, Status string
		Error      *struct{ Message string }
		Items      []item
	}
	TokenUsage struct {
		Total struct{ InputTokens, OutputTokens, CachedInputTokens, CacheWriteInputTokens int }
	}
}

func (s *session) result(hw grader.Homework) (grader.Result, error) {
	var usage grader.Usage
	var final string
	for {
		var m rpcMessage
		var err error
		if len(s.early) > 0 {
			m = s.early[0]
			s.early = s.early[1:]
		} else if m, err = s.next(); err != nil {
			return grader.Result{}, err
		}
		if m.ID != nil {
			if err = s.reply(m); err != nil {
				return grader.Result{}, err
			}
			continue
		}
		switch m.Method {
		case "item/completed", "thread/tokenUsage/updated", "turn/completed":
		default:
			continue
		}
		var p turnEvent
		if err = json.Unmarshal(m.Params, &p); err != nil {
			return grader.Result{}, fmt.Errorf("Codex %s: %w", m.Method, err)
		}
		if p.ThreadID != s.threadID {
			continue
		}
		if m.Method == "turn/completed" {
			if p.Turn.ID != s.turnID {
				continue
			}
			if p.Turn.Status != "completed" {
				if p.Turn.Error != nil {
					return grader.Result{}, fmt.Errorf("Codex turn %s: %s", p.Turn.Status, p.Turn.Error.Message)
				}
				return grader.Result{}, fmt.Errorf("Codex turn %s", p.Turn.Status)
			}
			for _, item := range p.Turn.Items {
				if item.Type == "agentMessage" && item.Phase != "commentary" {
					final = item.Text
				}
			}
			return parseResult(final, usage, hw)
		}
		if p.TurnID != s.turnID {
			continue
		}
		switch m.Method {
		case "item/completed":
			if p.Item.Type == "agentMessage" {
				if p.Item.Phase == "commentary" {
					s.progress(p.Item.Text)
				} else {
					final = p.Item.Text
				}
			}
		case "thread/tokenUsage/updated":
			u := p.TokenUsage.Total
			usage = grader.Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, CacheReadTokens: u.CachedInputTokens, CacheCreationTokens: u.CacheWriteInputTokens}
		}
	}
}

// Pointer fields distinguish a legitimate zero score or index from a missing one.
func parseResult(text string, usage grader.Usage, hw grader.Homework) (grader.Result, error) {
	if strings.TrimSpace(text) == "" {
		return grader.Result{}, errors.New("Codex completed without a grade")
	}
	var report struct {
		Grades []struct {
			Index    *int
			Score    *float64
			Feedback *string
		}
		Feedback *string
	}
	if err := json.Unmarshal([]byte(text), &report); err != nil {
		return grader.Result{}, fmt.Errorf("invalid Codex grade: %w", err)
	}
	if report.Feedback == nil {
		return grader.Result{}, errors.New("Codex omitted overall feedback")
	}
	result := grader.Result{Feedback: *report.Feedback, Usage: usage}
	for _, g := range report.Grades {
		if g.Index == nil || g.Score == nil || g.Feedback == nil {
			return grader.Result{}, errors.New("incomplete Codex question grade")
		}
		result.Grades = append(result.Grades, grader.Grade{Index: *g.Index, Score: *g.Score, Feedback: *g.Feedback})
	}
	if err := result.Validate(hw); err != nil {
		return grader.Result{}, fmt.Errorf("invalid Codex grade: %w", err)
	}
	sort.Slice(result.Grades, func(i, j int) bool { return result.Grades[i].Index < result.Grades[j].Index })
	return result, nil
}
