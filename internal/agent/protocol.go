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
	events           func(Event) error
	early            []rpcMessage
	streams          map[string]*stream // Agent output items seen during this turn, by item ID.
	streamFinal      bool               // Chat turns stream their plain-text final answer.
	identifyOnly     bool               // A membership turn produces no grades.
	grading          bool               // Grading turns expose Codex's built-in tools.
}

// stream tracks one streamed item so final JSON answers stay out of the live
// view and streamed commentary is not repeated when the item completes.
type stream struct {
	phase    string
	prefix   string // Leading text, held until the item's kind is known.
	hidden   bool
	streamed bool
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
		ThreadID, TurnID, Tool, CallID string
		Arguments                      json.RawMessage
	}
	err := json.Unmarshal(m.Params, &p)
	tool, allowed := s.tools[p.Tool]
	if err == nil && (!allowed || s.turnID == "" || p.ThreadID != s.threadID || p.TurnID != s.turnID) {
		err = errors.New("grading tool unavailable for this turn")
	}
	var output string
	if err == nil {
		id := p.CallID
		if id == "" {
			id = string(m.ID)
		}
		// Live turns report each call's lifecycle so the activity view can show
		// it running and then finished; plain progress only gets the label.
		live := s.streamFinal || s.events != nil
		if live {
			s.emit(Event{Kind: EventTool, ItemID: id, Text: tool.label, ToolStatus: "running"})
		} else if tool.label != "" && s.progress != nil {
			s.progress(tool.label)
		}
		output, err = tool.call(s.ctx, p.Arguments)
		if live && s.ctx.Err() == nil {
			event := Event{Kind: EventTool, ItemID: id, Text: tool.label, ToolStatus: "succeeded"}
			if err != nil {
				event.ToolStatus = "failed"
				event.ToolError = err.Error()
			}
			s.emit(event)
		}
	}
	if err != nil {
		output = strings.TrimSpace(output + "\n" + err.Error())
	}
	return s.encode.Encode(map[string]any{"id": m.ID, "result": map[string]any{"success": err == nil, "contentItems": []map[string]string{{"type": "inputText", "text": output}}}})
}

type item struct{ ID, Type, Phase, Text string }
type turnEvent struct {
	ThreadID, TurnID string
	ItemID, Delta    string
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

func (s *session) readOutput() (string, grader.Usage, error) {
	var usage grader.Usage
	var final string
	for {
		var m rpcMessage
		var err error
		if len(s.early) > 0 {
			m = s.early[0]
			s.early = s.early[1:]
		} else if m, err = s.next(); err != nil {
			return "", usage, err
		}
		if m.ID != nil {
			if err = s.reply(m); err != nil {
				return "", usage, err
			}
			continue
		}
		switch m.Method {
		case "item/completed", "thread/tokenUsage/updated", "turn/completed",
			"item/started", "item/agentMessage/delta", "item/reasoning/summaryTextDelta", "item/reasoning/summaryPartAdded":
		default:
			continue
		}
		var p turnEvent
		if err = json.Unmarshal(m.Params, &p); err != nil {
			return "", usage, fmt.Errorf("Codex %s: %w", m.Method, err)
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
					return "", usage, fmt.Errorf("Codex turn %s: %s", p.Turn.Status, p.Turn.Error.Message)
				}
				return "", usage, fmt.Errorf("Codex turn %s", p.Turn.Status)
			}
			for _, item := range p.Turn.Items {
				if item.Type == "agentMessage" && item.Phase != "commentary" {
					final = item.Text
				}
			}
			return final, usage, nil
		}
		if p.TurnID != s.turnID {
			continue
		}
		switch m.Method {
		case "item/started":
			if p.Item.Type == "agentMessage" {
				s.stream(p.Item.ID).phase = p.Item.Phase
			}
		case "item/agentMessage/delta":
			s.messageDelta(p.ItemID, p.Delta)
		case "item/reasoning/summaryTextDelta":
			s.emit(Event{Kind: EventReasoning, ItemID: p.ItemID, Text: p.Delta})
		case "item/reasoning/summaryPartAdded":
			s.emit(Event{Kind: EventReasoning, ItemID: p.ItemID, Text: "\n\n"})
		case "item/completed":
			if p.Item.Type == "agentMessage" {
				if p.Item.Phase == "commentary" {
					if st := s.streams[p.Item.ID]; st != nil && st.streamed {
						break
					}
					if s.streamFinal {
						s.emit(Event{Kind: EventCommentary, ItemID: p.Item.ID, Text: p.Item.Text})
					} else if s.progress != nil {
						s.progress(p.Item.Text)
					}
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

func (s *session) stream(id string) *stream {
	if s.streams == nil {
		s.streams = make(map[string]*stream)
	}
	st := s.streams[id]
	if st == nil {
		st = new(stream)
		s.streams[id] = st
	}
	return st
}

func (s *session) emit(e Event) {
	if s.events != nil && e.Text != "" {
		s.events(e)
	}
}

// messageDelta streams commentary. Structured final answers are JSON, so an
// item whose text opens with "{" or is marked final is summarized instead.
func (s *session) messageDelta(id, delta string) {
	st := s.stream(id)
	if st.hidden || s.events == nil {
		return
	}
	if s.streamFinal {
		kind := EventMessage
		if st.phase == "commentary" {
			kind = EventCommentary
		}
		st.streamed = true
		s.emit(Event{Kind: kind, ItemID: id, Text: delta})
		return
	}
	if !st.streamed {
		st.prefix += delta
		trimmed := strings.TrimSpace(st.prefix)
		if trimmed == "" {
			return
		}
		if st.phase == "final_answer" || strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			st.hidden = true
			if s.progress != nil && !s.identifyOnly {
				s.progress("Writing final grades")
			}
			return
		}
		st.streamed = true
		delta, st.prefix = strings.TrimLeft(st.prefix, " \n"), ""
	}
	s.emit(Event{Kind: EventMessage, ItemID: id, Text: delta})
}

// Pointer fields distinguish a legitimate zero score or index from a missing one.
type assessment struct {
	Grades []struct {
		Index       *int
		Score       *float64
		Feedback    *string
		Annotations grader.PDFAnnotations
	}
	Feedback *string
}

func (a assessment) scores() ([]grader.Grade, error) {
	if a.Feedback == nil {
		return nil, errors.New("Codex omitted overall feedback")
	}
	var grades []grader.Grade
	for _, g := range a.Grades {
		if g.Index == nil || g.Score == nil || g.Feedback == nil {
			return nil, errors.New("incomplete Codex question grade")
		}
		grades = append(grades, grader.Grade{Index: *g.Index, Score: *g.Score, Feedback: *g.Feedback, Annotations: g.Annotations})
	}
	sort.Slice(grades, func(i, j int) bool { return grades[i].Index < grades[j].Index })
	return grades, nil
}

func parseResult(text string, usage grader.Usage, hw grader.Homework) (grader.Result, error) {
	if strings.TrimSpace(text) == "" {
		return grader.Result{}, errors.New("Codex completed without a grade")
	}
	var report struct {
		assessment
		GroupName string
		Members   []struct {
			assessment
			Student  grader.Student
			Evidence string
		}
		Unresolved *string
	}
	if err := json.Unmarshal([]byte(text), &report); err != nil {
		return grader.Result{}, fmt.Errorf("invalid Codex grade: %w", err)
	}
	result := grader.Result{Usage: usage}
	if hw.GroupWork {
		result.GroupName = strings.TrimSpace(report.GroupName)
		if err := checkMembership(report.Unresolved); err != nil {
			return grader.Result{}, err
		}
		for _, member := range report.Members {
			grades, err := member.scores()
			if err != nil {
				return grader.Result{}, err
			}
			member.Student.Name = strings.TrimSpace(member.Student.Name)
			member.Student.ID = strings.TrimSpace(member.Student.ID)
			result.Members = append(result.Members, grader.MemberResult{Student: member.Student, Evidence: member.Evidence, Grades: grades, Feedback: *member.Feedback})
		}
	} else {
		grades, err := report.scores()
		if err != nil {
			return grader.Result{}, err
		}
		result.Grades, result.Feedback = grades, *report.Feedback
	}
	if err := result.Validate(hw); err != nil {
		return grader.Result{}, fmt.Errorf("invalid Codex grade: %w", err)
	}
	return result, nil
}
