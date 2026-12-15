package gradebookmcp

import (
	"context"
	"encoding/base64"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
)

// SubmissionFileAdder appends a snapshot through the active grading session.
type SubmissionFileAdder func(ctx context.Context, classID int64, homeworkID, studentID string, file agent.ChatAttachment) (grader.Student, bool, error)

func registerSubmissionFile(server *mcp.Server, addFile SubmissionFileAdder) {
	type submissionFileInput struct {
		homeworkKey
		StudentID string `json:"studentId" jsonschema:"Exact student ID returned by get_class including any leading zeros"`
		Filename  string `json:"filename" jsonschema:"Original filename without a directory"`
		Data      string `json:"data" jsonschema:"Standard base64 of the actual file bytes, up to 4 MiB decoded"`
	}
	type submissionFileOutput struct {
		homeworkKey
		StudentID   string `json:"studentId"`
		StudentName string `json:"studentName"`
		Filename    string `json:"filename"`
		Added       bool   `json:"added"`
	}
	addTool(server, agent.AddSubmissionFileToolName,
		"Append one uploaded file to an individual homework submission. Use list_homeworks and get_class to verify the target. Supply the actual bytes as base64 and call once per file. An identical retry returns added=false. Saved grades are preserved.",
		false, false, func(ctx context.Context, in submissionFileInput) (submissionFileOutput, error) {
			if in.Data == "" || len(in.Data) > base64.StdEncoding.EncodedLen(agent.MaxChatAttachmentBytes) {
				return submissionFileOutput{}, errors.New("supply a nonempty base64 file of at most 4 MiB")
			}
			data, err := base64.StdEncoding.DecodeString(in.Data)
			if err != nil || len(data) == 0 || len(data) > agent.MaxChatAttachmentBytes {
				return submissionFileOutput{}, errors.New("supply a nonempty base64 file of at most 4 MiB")
			}
			student, added, err := addFile(ctx, in.ClassID, in.HomeworkID, in.StudentID, agent.ChatAttachment{Name: in.Filename, Data: data})
			if err != nil {
				return submissionFileOutput{}, err
			}
			return submissionFileOutput{in.homeworkKey, in.StudentID, student.Name, in.Filename, added}, nil
		})
}
