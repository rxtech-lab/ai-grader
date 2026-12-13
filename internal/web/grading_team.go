package web

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
)

type gradingReviewer struct {
	Agent        string `json:"agent"`
	Model        string `json:"model"`
	Instructions string `json:"instructions"`
}

type gradingTeam struct {
	Reviewers []gradingReviewer `json:"reviewers,omitempty"`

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

// Older clients and workspace preferences store one reviewer in flat fields.
func (t gradingTeam) panel() []gradingReviewer {
	if t.Reviewers != nil {
		return t.Reviewers
	}
	return []gradingReviewer{{Agent: t.Reviewer, Model: t.ReviewerModel, Instructions: t.ReviewerInstructions}}
}

func (s *Server) validateReviewers(team *gradingTeam) error {
	if team == nil || !team.Enabled {
		return nil
	}
	panel := team.panel()
	if len(panel) == 0 {
		return fmt.Errorf("choose at least one reviewer")
	}
	for i, r := range panel {
		key, err := s.validateGradingAgent(strings.TrimSpace(r.Agent))
		if err != nil {
			return fmt.Errorf("reviewer %d: %w", i+1, err)
		}
		if key == "" {
			return fmt.Errorf("choose an agent for reviewer %d", i+1)
		}
		panel[i].Agent = key
	}
	team.Reviewer, team.ReviewerModel, team.ReviewerInstructions = panel[0].Agent, panel[0].Model, panel[0].Instructions
	return nil
}

func addUsage(total *grader.Usage, next grader.Usage) {
	total.InputTokens += next.InputTokens
	total.OutputTokens += next.OutputTokens
	total.CacheReadTokens += next.CacheReadTokens
	total.CacheCreationTokens += next.CacheCreationTokens
	total.TotalCostUSD += next.TotalCostUSD
	if next.Model != "" {
		if total.Model != "" {
			total.Model += " → "
		}
		total.Model += next.Model
	}
}

type reviewHistory struct {
	Draft             grader.Result
	InstructorAnswers []instructorReply
	Reviews           []grader.Result `json:",omitempty"`
}
type instructorReply struct{ Question, Answer string }

func (s *Server) gradeWithTeam(ctx context.Context, req agent.Request, primary string, team gradingTeam, saved *grader.Result, progress func(string), beginReview func()) (grader.Result, error) {
	panel := team.panel()
	var main agent.Provider
	var err error
	if saved == nil || len(panel) > 1 {
		main, err = s.teamProvider(primary)
		if err != nil {
			return grader.Result{}, err
		}
	}
	if req.IdentifyOnly {
		return main.Grade(ctx, req, progress)
	}
	req.RoleInstructions = team.Instructions
	if !team.Enabled {
		return main.Grade(ctx, req, progress)
	}
	if len(panel) == 0 {
		return grader.Result{}, fmt.Errorf("choose at least one reviewer")
	}

	var history reviewHistory
	var usage grader.Usage
	if ask := req.AskInstructor; ask != nil {
		req.AskInstructor = func(ctx context.Context, q agent.InstructorQuestion) (string, error) {
			answer, err := ask(ctx, q)
			if err == nil {
				history.InstructorAnswers = append(history.InstructorAnswers, instructorReply{q.Unresolved, answer})
			}
			return answer, err
		}
	}
	if saved != nil {
		history.Draft = *saved
	} else {
		progress("Main grader · " + primary)
		history.Draft, err = main.Grade(ctx, req, progress)
		if err != nil {
			return grader.Result{}, fmt.Errorf("main grader: %w", err)
		}
		addUsage(&usage, history.Draft.Usage)
	}

	run := func(provider agent.Provider, turn agent.Request, label string) (grader.Result, error) {
		if err := ctx.Err(); err != nil {
			return grader.Result{}, err
		}
		data, err := json.Marshal(history)
		if err != nil {
			return grader.Result{}, err
		}
		turn.ReviewContext = string(data)
		beginReview()
		progress(label)
		result, err := provider.Grade(ctx, turn, progress)
		if err != nil {
			return grader.Result{}, fmt.Errorf("%s: %w", label, err)
		}
		addUsage(&usage, result.Usage)
		return result, ctx.Err()
	}

	var final grader.Result
	for i, r := range panel {
		provider, err := s.teamProvider(r.Agent)
		if err != nil {
			return grader.Result{}, fmt.Errorf("reviewer %d: %w", i+1, err)
		}
		turn := req
		turn.Model, turn.RoleInstructions = r.Model, r.Instructions
		turn.PeerReview = len(panel) > 1
		label := fmt.Sprintf("Reviewer %d of %d · %s", i+1, len(panel), r.Agent)
		if r.Model != "" {
			label += " · " + r.Model
		}
		result, err := run(provider, turn, label)
		if err != nil {
			return grader.Result{}, err
		}
		history.Reviews = append(history.Reviews, result)
		final = result
	}
	if len(panel) > 1 {
		req.ReconcileReviews = true
		final, err = run(main, req, "Main grader · Reconcile reviews")
		if err != nil {
			return grader.Result{}, err
		}
	}
	final.Usage = usage
	return final, nil
}

// savedAssessment copies only rubric evidence for the selected submission.
// Called with sess.mu held. Prior token usage belongs to the previous run.
func (sess *session) savedAssessment(index int) *grader.Result {
	if !sess.alreadyGraded(index) {
		return nil
	}
	sub := sess.queue[index]
	var result grader.Result
	for _, r := range sess.records {
		if !sess.hw.GroupWork {
			if r.Student.ID == sub.Student.ID {
				return &grader.Result{Grades: r.Grades, Feedback: r.Feedback}
			}
			continue
		}
		if r.GroupKey != sub.GroupKey() {
			continue
		}
		result.GroupName = r.GroupName
		result.Members = append(result.Members, grader.MemberResult{
			Student: grader.Student{ID: r.Student.DisplayID(), Name: r.Student.Name}, Evidence: r.MemberEvidence, Grades: r.Grades, Feedback: r.Feedback})
	}
	if len(result.Members) == 0 {
		return nil
	}
	return &result
}
