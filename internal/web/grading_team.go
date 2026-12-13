package web

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
)

type gradingTeam struct {
	Instructions         string `json:"instructions"`
	Enabled              bool   `json:"enabled"`
	Reviewer             string `json:"reviewer"`
	ReviewerModel        string `json:"reviewerModel"`
	ReviewerInstructions string `json:"reviewerInstructions"`
}

func (s *Server) teamProvider(key string) (agent.Provider, error) {
	if key == "codex" {
		return s.provider, nil
	}
	if id, ok := agent.ParseACPAgent(key); ok && s.runtimes != nil && s.runtimes.ACP != nil {
		return s.runtimes.ACP.Provider(id), nil
	}
	return nil, fmt.Errorf("grading agent %q is unavailable", key)
}

func (s *Server) gradeWithTeam(ctx context.Context, req agent.Request, primary string, team gradingTeam, progress func(string), beginReview func()) (grader.Result, error) {
	main, err := s.teamProvider(primary)
	if err != nil {
		return grader.Result{}, err
	}
	if req.IdentifyOnly {
		return main.Grade(ctx, req, progress)
	}
	req.RoleInstructions = team.Instructions
	if !team.Enabled {
		return main.Grade(ctx, req, progress)
	}
	reviewer, err := s.teamProvider(team.Reviewer)
	if err != nil {
		return grader.Result{}, err
	}
	progress("Main grader · " + primary)
	draftReq := req
	type clarification struct{ Question, Answer string }
	var answers []clarification
	if req.AskInstructor != nil {
		draftReq.AskInstructor = func(ctx context.Context, q agent.InstructorQuestion) (string, error) {
			answer, err := req.AskInstructor(ctx, q)
			if err == nil {
				answers = append(answers, clarification{q.Unresolved, answer})
			}
			return answer, err
		}
	}
	draft, err := main.Grade(ctx, draftReq, progress)
	if err != nil {
		return grader.Result{}, fmt.Errorf("main grader: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return grader.Result{}, err
	}
	data, err := json.Marshal(struct {
		Draft             grader.Result
		InstructorAnswers []clarification
	}{draft, answers})
	if err != nil {
		return grader.Result{}, err
	}
	beginReview()
	progress("Reviewer · " + team.Reviewer)
	req.Model = team.ReviewerModel
	req.RoleInstructions = team.ReviewerInstructions
	req.ReviewContext = string(data)
	final, err := reviewer.Grade(ctx, req, progress)
	if err != nil {
		return grader.Result{}, fmt.Errorf("reviewer: %w", err)
	}
	u := &final.Usage
	u.InputTokens += draft.Usage.InputTokens
	u.OutputTokens += draft.Usage.OutputTokens
	u.CacheReadTokens += draft.Usage.CacheReadTokens
	u.CacheCreationTokens += draft.Usage.CacheCreationTokens
	u.TotalCostUSD += draft.Usage.TotalCostUSD
	if draft.Usage.Model != "" {
		u.Model = draft.Usage.Model + " → " + u.Model
	}
	return final, nil
}
