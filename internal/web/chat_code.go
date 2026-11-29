package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/runner"
)

type chatSelectionScope struct {
	ClassID    int64  `json:"classId"`
	HomeworkID string `json:"homeworkId"`
	StudentID  string `json:"studentId"`
}

// chatCodeTool binds code execution to a fresh sandbox for this chat turn.
// The selected upload paths come from the gradebook session, never tool input.
func (s *Server) chatCodeTool(turn context.Context, cancelTurn context.CancelFunc, scope chatSelectionScope) (agent.ChatTool, func(error) error) {
	var mu sync.Mutex
	var attempt *runner.Handle
	var run func(context.Context, json.RawMessage) (string, error)
	var closeTools func()
	var setupErr error
	spec := runner.Spec()
	schema, _ := json.Marshal(spec["inputSchema"])
	tool := agent.ChatTool{
		Name: runner.ToolName, InputSchema: schema,
		Description: spec["description"].(string) + " The latest uploads for the selected student, when present, are copied to the workspace root. Start by listing the directory if you need to inspect them.",
		Call: func(ctx context.Context, args json.RawMessage) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			if err := turn.Err(); err != nil {
				return "", err
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if run == nil && setupErr == nil {
				if attempt, setupErr = s.reserveChatCode(ctx, turn, cancelTurn, scope); setupErr == nil {
					var tools []agent.ChatTool
					tools, closeTools, setupErr = agent.MCPTools(turn, runner.NewCodeToolServer(attempt), false)
					if setupErr == nil {
						run = tools[0].Call // The server registers only run_grading_code.
					}
				}
			}
			if setupErr != nil {
				return "", setupErr
			}
			return run(ctx, args)
		},
	}
	return tool, func(outcome error) error {
		mu.Lock()
		defer mu.Unlock()
		if closeTools != nil {
			closeTools()
		}
		if attempt != nil {
			return attempt.Finish(errors.Join(setupErr, outcome))
		}
		return nil
	}
}

func (s *Server) reserveChatCode(ctx, turn context.Context, cancelTurn context.CancelFunc, scope chatSelectionScope) (*runner.Handle, error) {
	title, who, paths, err := s.chatUploads(ctx, scope)
	if err != nil {
		return nil, err
	}
	mgr := s.sandboxes
	if err := mgr.Admission(); err != nil {
		return nil, fmt.Errorf("Docker is unavailable: %w", err)
	}
	attempt, _ := mgr.Reserve(turn, cancelTurn, title, who)
	if attempt == nil {
		return nil, errors.New("no Docker workspace is available; try again when a container slot is free")
	}
	if !attempt.Enabled() {
		return attempt, errors.New("Docker execution is disabled in Containers settings")
	}
	ctx, cancel := attempt.Context(ctx)
	defer cancel()
	if err := attempt.Start(ctx); err != nil {
		return attempt, err
	}
	return attempt, attempt.StageUploads(ctx, paths)
}

func (s *Server) chatUploads(ctx context.Context, scope chatSelectionScope) (title, who string, paths []string, err error) {
	title = "Assistant"
	if scope.HomeworkID == "" {
		return title, "", nil, nil
	}
	hw, err := s.db.Homework(ctx, scope.ClassID, scope.HomeworkID)
	if err != nil {
		return title, "", nil, err
	}
	title += " · " + hw.GradebookTitle()
	if scope.StudentID == "" {
		return title, "", nil, nil
	}
	sess := s.existingSession(hw.GradebookID())
	if sess != nil {
		sess.mu.Lock()
		defer sess.mu.Unlock()
		for _, row := range sess.rows {
			if row.ID != scope.StudentID || sess.hiddenFiles(row.Submission) {
				continue
			}
			who = row.Name
			switch {
			case row.Submission < 0:
			case row.Submission < len(sess.filePaths):
				paths = slices.Clone(sess.filePaths[row.Submission])
			case row.Submission-len(sess.filePaths) < len(sess.extras):
				paths = slices.Clone(sess.extras[row.Submission-len(sess.filePaths)])
			}
			return title, who, paths, nil
		}
	}
	return title, "", nil, errors.New("the selected submission changed; reopen the homework and try again")
}
