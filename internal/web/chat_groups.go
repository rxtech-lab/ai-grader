package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
)

type chatGroup struct {
	queue           int
	sub             grader.Submission
	ID              string           `json:"groupId"`
	Name            string           `json:"name"`
	File            string           `json:"file"`
	AdditionalFiles []string         `json:"additionalFiles,omitempty"`
	Selected        bool             `json:"selected,omitempty"`
	Members         []grader.Student `json:"members"`
}

type groupEdit struct {
	ID      string `json:"groupId" jsonschema:"Exact groupId from list_groups in this turn"`
	Name    string `json:"name,omitempty" jsonschema:"New team name only if requested"`
	Members []struct {
		ID       string `json:"studentId,omitempty" jsonschema:"Exact student ID, preserving leading zeros"`
		Name     string `json:"name,omitempty" jsonschema:"Official student name, required if no ID"`
		Evidence string `json:"evidence,omitempty" jsonschema:"Source of the assignment, such as a roster file and row"`
	} `json:"members" jsonschema:"Complete final list including retained students"`
}

// Keep local paths and the authority to edit a specific report on the server.
// An ID expires when the submission, name or membership changes.
func (sess *session) chatGroups(scope chatSelectionScope) []chatGroup {
	groups := []chatGroup{}
	for _, g := range sess.reviewGroups() {
		var sub grader.Submission
		if g.Queue >= 0 {
			sub = sess.queue[g.Queue]
		} else {
			// Saved groups can be edited even if the source isn't on this computer.
			for _, record := range sess.records {
				if record.Student.ID == g.RowIDs[0] {
					sub.Path = record.GroupKey
					if len(record.SubmissionPaths) > 1 {
						sub.AdditionalPaths = record.SubmissionPaths[1:]
					}
					break
				}
			}
		}
		members := sess.groupMembers(sub.GroupKey())
		if members == nil {
			members = []grader.Student{}
		}
		data, _ := json.Marshal([]any{sess.key, sess.generation, g.ID, g.Name, g.RowIDs, members, sub.AdditionalPaths})
		id := fmt.Sprintf("%x", sha256.Sum256(data))[:24]
		selected := scope.ClassID == sess.class.ID && scope.HomeworkID == sess.hw.ID && slices.Contains(g.RowIDs, scope.StudentID)
		group := chatGroup{queue: g.Queue, sub: sub, ID: id, Name: g.Name, File: g.File, Selected: selected, Members: members}
		for _, path := range sub.AdditionalPaths {
			group.AdditionalFiles = append(group.AdditionalFiles, filepath.Base(path))
		}
		groups = append(groups, group)
	}
	return groups
}

func (s *Server) chatGroupTools(scope chatSelectionScope) ([]agent.ChatTool, error) {
	schema, err := jsonschema.For[groupEdit](nil)
	if err != nil {
		return nil, err
	}
	input, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	listed := map[string]*session{}
	return []agent.ChatTool{
		{Name: "list_groups", Description: "List group reports in a group homework, including reports with no members yet. Open the submission files first if the list is empty.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"classId":{"type":"integer"},"homeworkId":{"type":"string"}},"required":["classId","homeworkId"],"additionalProperties":false}`),
			Call: func(ctx context.Context, args json.RawMessage) (string, error) {
				var in chatSelectionScope
				if err := json.Unmarshal(args, &in); err != nil {
					return "", err
				}
				sess, err := s.homeworkSession(ctx, in.ClassID, in.HomeworkID)
				if err != nil {
					return "", err
				}
				sess.mu.Lock()
				defer sess.mu.Unlock()
				if !sess.hw.GroupWork {
					return "", errors.New("choose a group homework")
				}
				groups := sess.chatGroups(scope)
				mu.Lock()
				for _, group := range groups {
					listed[group.ID] = sess
				}
				mu.Unlock()
				data, err := json.Marshal(groups)
				return string(data), err
			}},
		{Name: agent.UpdateGroupToolName, Description: "Create a team for an unresolved report or update an existing group. Supply the complete intended membership. For an unassigned report matching an existing team exactly, links it as another upload to that team and returns attachedTo. Omit name when linking. Never clears grades or moves marked students.", InputSchema: input,
			Call: func(ctx context.Context, args json.RawMessage) (string, error) {
				var edit groupEdit
				dec := json.NewDecoder(bytes.NewReader(args))
				dec.DisallowUnknownFields()
				if err := dec.Decode(&edit); err != nil {
					return "", err
				}
				mu.Lock()
				sess := listed[edit.ID]
				mu.Unlock()
				if sess == nil {
					return "", errors.New("call list_groups and use a returned groupId")
				}
				return sess.editChatGroup(ctx, edit)
			}},
	}, nil
}

func (sess *session) checkGroupJob(index int) error {
	if index >= 0 {
		switch sess.jobs[index].status {
		case jobGrading, jobQueued, jobCanceling:
			return fmt.Errorf("finish or cancel the active job for %q before updating the team", filepath.Base(sess.queue[index].Path))
		}
	}
	return nil
}

func (sess *session) editChatGroup(ctx context.Context, edit groupEdit) (string, error) {
	sess.op.Lock()
	defer sess.op.Unlock()
	sess.groupSave.Lock()
	defer sess.groupSave.Unlock()
	if err := sess.reload(ctx); err != nil {
		return "", err
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed || !sess.hw.GroupWork {
		return "", errors.New("reopen the group homework")
	}
	for _, g := range sess.chatGroups(chatSelectionScope{}) {
		if g.ID != edit.ID {
			continue
		}
		if err := sess.checkGroupJob(g.queue); err != nil {
			return "", err
		}
		result := grader.Result{GroupName: strings.TrimSpace(edit.Name)}
		for _, m := range edit.Members {
			evidence := strings.TrimSpace(m.Evidence)
			if evidence == "" {
				evidence = "Assigned by the instructor in Assistant chat."
			}
			result.Members = append(result.Members, grader.MemberResult{Student: grader.Student{ID: m.ID, Name: m.Name}, Evidence: evidence})
		}
		sub := g.sub
		save := sess.srv.db.EditGroupMembership
		response := map[string]any{"saved": true}
		if len(g.Members) == 0 {
			owner, err := sess.groupUploadOwner(sub, result)
			if err != nil {
				return "", err
			}
			if owner >= 0 {
				if err := sess.checkGroupJob(owner); err != nil {
					return "", err
				}
				sub = withGroupUpload(sess.queue[owner], sub)
				save = sess.srv.db.AttachGroupUpload
				response["attachedTo"] = filepath.Base(sub.Path)
			}
		}
		book, err := save(ctx, sess.hw, sub, sess.class.ID, result)
		if err != nil {
			return "", err
		}
		sess.useGradebook(book)
		sess.rebuild()
		sess.touch()
		response["members"] = sess.groupMembers(sub.GroupKey())
		data, err := json.Marshal(response)
		return string(data), err
	}
	return "", errors.New("the report or its members changed; call list_groups again")
}
