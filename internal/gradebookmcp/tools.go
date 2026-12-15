package gradebookmcp

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/confirmation"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/storage"
)

type classInfo struct {
	ID           int64  `json:"classId"`
	Name         string `json:"name"`
	CourseNumber string `json:"courseNumber"`
	Term         string `json:"term"`
	Year         int    `json:"year"`
	Size         int    `json:"studentCount"`
}

func classDetails(c roster.Summary) classInfo {
	return classInfo{c.ID, c.Name, c.CourseNumber, string(c.Term), c.Year, c.Size}
}

type classKey struct {
	ClassID int64 `json:"classId" jsonschema:"Class ID returned by list_classes"`
}

type offeringInput struct {
	Name         string `json:"name"`
	CourseNumber string `json:"courseNumber"`
	Term         string `json:"term" jsonschema:"Spring, Summer, Fall, or Winter"`
	Year         int    `json:"year"`
}

func (in offeringInput) summary(id int64) roster.Summary {
	return roster.Summary{ID: id, Name: in.Name, CourseNumber: in.CourseNumber, Term: roster.Term(in.Term), Year: in.Year}
}

type homeworkKey struct {
	ClassID    int64  `json:"classId" jsonschema:"Class ID from list_homeworks, or 0 for legacy homework"`
	HomeworkID string `json:"homeworkId" jsonschema:"Portable homework ID from list_homeworks"`
}

type homeworkInfo struct {
	homeworkKey
	Title       string  `json:"title"`
	TotalPoints float64 `json:"totalPoints"`
	GroupWork   bool    `json:"groupWork"`
}

func homeworkDetails(hw grader.Homework) homeworkInfo {
	return homeworkInfo{homeworkKey{hw.ClassID, hw.ID}, hw.GradebookTitle(), hw.TotalPoints, hw.GroupWork}
}

type homeworkSpec struct {
	homeworkInfo
	Spec grader.Homework `json:"spec"`
}

type deleteResult struct {
	Deleted      bool   `json:"deleted"`
	Confirmation string `json:"confirmation,omitempty"`
}

type deleteConfirmation struct {
	Confirmation string `json:"confirmation,omitempty" jsonschema:"Single-use token returned by the first call; pass it only after the user confirms again"`
}

func confirmDeletion(tokens *confirmation.Deletions, target, token string, move func() error) (deleteResult, error) {
	if token == "" {
		return deleteResult{Confirmation: tokens.Begin(target)}, nil
	}
	if !tokens.Consume(token, target) {
		return deleteResult{}, errors.New("deletion confirmation expired or is for a different item; ask the user again")
	}
	err := move()
	return deleteResult{Deleted: err == nil}, err
}

func addTool[I, O any](server *mcp.Server, name, description string, readOnly, destructive bool, call func(context.Context, I) (O, error)) {
	registerTool(server, &mcp.Tool{Name: name, Description: description}, readOnly, destructive, call)
}

func registerTool[I, O any](server *mcp.Server, tool *mcp.Tool, readOnly, destructive bool, call func(context.Context, I) (O, error)) {
	tool.Annotations = &mcp.ToolAnnotations{
		ReadOnlyHint: readOnly, DestructiveHint: &destructive, OpenWorldHint: new(bool),
	}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in I) (*mcp.CallToolResult, O, error) {
		out, err := call(ctx, in)
		return nil, out, err
	})
}

// Describe nested rubric questions with a JSON Schema reference. The SDK's
// default schema inference cannot infer a recursive Go type.
func rubricSchema[T any]() *jsonschema.Schema {
	type question grader.Question
	options := &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[grader.Question](): {Ref: "#/$defs/question"},
	}}
	root, err := jsonschema.For[T](options)
	if err != nil {
		panic(err)
	}
	nested, err := jsonschema.For[question](options)
	if err != nil {
		panic(err)
	}
	root.Defs = map[string]*jsonschema.Schema{"question": nested}
	return root
}

func newServer(db *storage.Store, workspace string, update HomeworkUpdater) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "grader", Version: "1.0.0"}, nil)
	tokens := new(confirmation.Deletions)
	registerClasses(s, db, tokens)
	registerHomeworks(s, db, workspace, tokens, update)
	type recycledItems struct {
		Items []storage.RecycledItem `json:"items"`
	}
	type restoredItem struct {
		Restored bool `json:"restored"`
	}
	addTool(s, "list_recycle_bin", "List deleted gradebook items available to restore.", true, false,
		func(ctx context.Context, _ struct{}) (recycledItems, error) {
			items, err := db.RecycleBin(ctx)
			return recycledItems{items}, err
		})
	addTool(s, "restore_recycled_item", "Restore an item using its kind and ID from list_recycle_bin.", false, false,
		func(ctx context.Context, in struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
		}) (restoredItem, error) {
			err := db.Restore(ctx, in.Kind, in.ID)
			return restoredItem{err == nil}, err
		})
	addTool(s, "get_homework_grades", "Get saved grades, overall feedback, question comments, and submission annotation notes for one homework. Optionally filter by student ID.", true, false,
		func(ctx context.Context, in gradesInput) (gradesOutput, error) { return homeworkGrades(ctx, db, in) })
	return s
}

func registerClasses(s *mcp.Server, db *storage.Store, tokens *confirmation.Deletions) {
	type classesOutput struct {
		Classes []classInfo `json:"classes"`
	}
	type classOutput struct {
		classInfo
		Students []grader.Student `json:"students"`
	}
	type updateInput struct {
		classKey
		offeringInput
	}
	type rosterInput struct {
		classKey
		Students []grader.Student `json:"students" jsonschema:"Roster entries; preserve leading zeros in studentId"`
	}
	addTool(s, "list_classes", "List class offerings and their IDs.", true, false,
		func(ctx context.Context, _ struct{}) (classesOutput, error) {
			classes, err := db.Classes(ctx)
			out := classesOutput{Classes: make([]classInfo, 0, len(classes))}
			for _, c := range classes {
				out.Classes = append(out.Classes, classDetails(c))
			}
			return out, err
		})
	addTool(s, "get_class", "Get a class offering and its roster.", true, false,
		func(ctx context.Context, in classKey) (classOutput, error) {
			if in.ClassID <= 0 {
				return classOutput{}, errors.New("choose a class ID from list_classes")
			}
			c, err := db.Class(ctx, in.ClassID, "")
			return classOutput{classDetails(c.Summary), append([]grader.Student{}, c.Members...)}, err
		})
	addTool(s, "create_class", "Create an empty class offering. Use import_class_roster to add students.", false, false,
		func(ctx context.Context, in offeringInput) (classInfo, error) {
			c, err := db.NewCourseClass(ctx, in.summary(0))
			return classDetails(c), err
		})
	addTool(s, "update_class", "Update name, course number, term, and year for a class.", false, true,
		func(ctx context.Context, in updateInput) (classInfo, error) {
			c, err := db.UpdateCourseClass(ctx, in.summary(in.ClassID))
			return classDetails(c), err
		})
	addTool(s, "import_class_roster", "Add students to a class or refresh existing roster entries by student ID.", false, true,
		func(ctx context.Context, in rosterInput) (classInfo, error) {
			c, err := db.ImportClassRoster(ctx, in.ClassID, in.Students)
			return classDetails(c), err
		})
	type deleteInput struct {
		classKey
		deleteConfirmation
	}
	addTool(s, "delete_class", "Move a class and its homework to the Recycle Bin. Ask the user to confirm, call without a token, then ask them again before calling with the returned confirmation token.", false, true,
		func(ctx context.Context, in deleteInput) (deleteResult, error) {
			if in.Confirmation == "" {
				if in.ClassID <= 0 {
					return deleteResult{}, errors.New("choose a class ID from list_classes")
				}
				if _, err := db.Class(ctx, in.ClassID, ""); err != nil {
					return deleteResult{}, err
				}
			}
			return confirmDeletion(tokens, "class:"+strconv.FormatInt(in.ClassID, 10), in.Confirmation,
				func() error { return db.DeleteCourseClass(ctx, in.ClassID) })
		})
}

func registerHomeworks(s *mcp.Server, db *storage.Store, workspace string, tokens *confirmation.Deletions, update HomeworkUpdater) {
	type listInput struct {
		ClassID *int64 `json:"classId,omitempty" jsonschema:"Omit for all classes, use 0 for legacy homework"`
	}
	type listOutput struct {
		Homeworks []homeworkInfo `json:"homeworks"`
	}
	type createInput struct {
		ClassID int64           `json:"classId" jsonschema:"Class ID, or 0 for legacy homework"`
		Spec    grader.Homework `json:"spec"`
	}
	type updateInput struct {
		homeworkKey
		Spec grader.Homework `json:"spec" jsonschema:"Complete revised rubric with the same homework ID"`
	}
	type renameInput struct {
		homeworkKey
		Name string `json:"name"`
	}
	addTool(s, "list_homeworks", "List active homework records. Optionally filter by class ID.", true, false,
		func(ctx context.Context, in listInput) (listOutput, error) {
			var homeworks []grader.Homework
			var err error
			if in.ClassID != nil && *in.ClassID != 0 {
				homeworks, err = db.ClassHomeworks(ctx, *in.ClassID)
			} else {
				homeworks, err = db.Homeworks(ctx)
			}
			out := listOutput{Homeworks: make([]homeworkInfo, 0, len(homeworks))}
			for _, hw := range homeworks {
				if in.ClassID == nil || hw.ClassID == *in.ClassID {
					out.Homeworks = append(out.Homeworks, homeworkDetails(hw))
				}
			}
			return out, err
		})
	registerTool(s, &mcp.Tool{Name: "get_homework", Description: "Get a homework's full rubric, including answer keys.", OutputSchema: rubricSchema[homeworkSpec]()}, true, false,
		func(ctx context.Context, in homeworkKey) (homeworkSpec, error) {
			hw, err := db.Homework(ctx, in.ClassID, in.HomeworkID)
			return homeworkSpec{homeworkDetails(hw), hw}, err
		})
	registerTool(s, &mcp.Tool{Name: "create_homework", Description: "Create a homework from a rubric in the selected class or legacy workspace.", InputSchema: rubricSchema[createInput]()}, false, false,
		func(ctx context.Context, in createInput) (homeworkInfo, error) {
			hw, err := db.HomeworkForClass(ctx, in.Spec, in.ClassID)
			if err != nil {
				return homeworkInfo{}, err
			}
			return homeworkDetails(hw), db.CreateHomework(ctx, hw, workspace)
		})
	registerTool(s, &mcp.Tool{Name: agent.UpdateHomeworkToolName, Description: "Save a complete revised rubric from get_homework. Use question answer fields for grading criteria and deductions. Changes that would invalidate saved grades are rejected.", InputSchema: rubricSchema[updateInput]()}, false, true,
		func(ctx context.Context, in updateInput) (homeworkInfo, error) {
			current, err := db.Homework(ctx, in.ClassID, in.HomeworkID)
			if err != nil {
				return homeworkInfo{}, err
			}
			revised := in.Spec
			revised.RecordID, revised.DisplayTitle = current.RecordID, current.DisplayTitle
			revised, err = db.HomeworkForClass(ctx, revised, current.ClassID)
			if err != nil {
				return homeworkInfo{}, err
			}
			return homeworkDetails(revised), update(ctx, current, revised)
		})
	addTool(s, "rename_homework", "Change the display name of a homework in the gradebook.", false, true,
		func(ctx context.Context, in renameInput) (homeworkInfo, error) {
			hw, err := db.Homework(ctx, in.ClassID, in.HomeworkID)
			if err != nil {
				return homeworkInfo{}, err
			}
			if err := db.RenameHomework(ctx, hw, in.Name); err != nil {
				return homeworkInfo{}, err
			}
			hw.DisplayTitle = strings.TrimSpace(in.Name)
			return homeworkDetails(hw), nil
		})
	type deleteInput struct {
		homeworkKey
		deleteConfirmation
	}
	addTool(s, "delete_homework", "Move a homework to the Recycle Bin. Ask the user to confirm, call without a token, then ask them again before calling with the returned confirmation token.", false, true,
		func(ctx context.Context, in deleteInput) (deleteResult, error) {
			hw, err := db.Homework(ctx, in.ClassID, in.HomeworkID)
			if err != nil {
				return deleteResult{}, err
			}
			return confirmDeletion(tokens, "homework:"+hw.GradebookID(), in.Confirmation,
				func() error { return db.SoftDeleteHomework(ctx, hw) })
		})
}

type gradesInput struct {
	homeworkKey
	StudentID string `json:"studentId,omitempty" jsonschema:"Filter by the gradebook's student ID, including leading zeros"`
	Offset    int    `json:"offset,omitempty" jsonschema:"Offset from the prior result's nextOffset"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum students to return (default 50, maximum 100)"`
}

type gradesOutput struct {
	Homework   homeworkInfo   `json:"homework"`
	Grades     []studentGrade `json:"grades"`
	NextOffset *int           `json:"nextOffset,omitempty"`
}

type studentGrade struct {
	Adjustment       float64         `json:"adjustment"`
	AdjustmentReason string          `json:"adjustmentReason,omitempty"`
	StudentID        string          `json:"studentId"`
	Name             string          `json:"name"`
	Score            *float64        `json:"score,omitempty"`
	Complete         bool            `json:"complete"`
	Feedback         string          `json:"feedback"`
	Questions        []questionGrade `json:"questions"`
}

type annotationComment struct {
	Part     string   `json:"part,omitempty"`
	Comment  string   `json:"comment"`
	Deducted *float64 `json:"deducted,omitempty"`
}

type questionGrade struct {
	Number      int                 `json:"number"`
	Title       string              `json:"title"`
	Score       float64             `json:"score"`
	Possible    float64             `json:"possiblePoints"`
	Feedback    string              `json:"feedback"`
	Annotations []annotationComment `json:"annotationComments,omitempty"`
}

func homeworkGrades(ctx context.Context, db *storage.Store, in gradesInput) (gradesOutput, error) {
	if in.Limit < 0 || in.Limit > 100 || in.Offset < 0 {
		return gradesOutput{}, errors.New("use a nonnegative offset and a limit between 1 and 100, or omit the limit")
	}
	if in.Limit == 0 {
		in.Limit = 50
	}
	hw, book, err := db.HomeworkGradebook(ctx, in.ClassID, in.HomeworkID)
	if err != nil {
		return gradesOutput{}, err
	}
	out := gradesOutput{Homework: homeworkDetails(hw), Grades: make([]studentGrade, 0, in.Limit)}
	var possible float64
	for _, q := range hw.Questions {
		possible += q.TotalPoints
	}
	var seen int
	for _, rec := range book.Class.ExportRows(book.Records, false) {
		id := rec.Student.DisplayID()
		if (len(rec.Grades) == 0 && rec.Feedback == "" && rec.Adjustment == 0) || (in.StudentID != "" && in.StudentID != id) {
			continue
		}
		if seen < in.Offset {
			seen++
			continue
		}
		if len(out.Grades) == in.Limit {
			out.NextOffset = &seen
			break
		}
		grade := studentGrade{Adjustment: rec.Adjustment, AdjustmentReason: rec.AdjustmentReason, StudentID: id, Name: rec.Student.Name, Complete: rec.Complete, Feedback: rec.Feedback, Questions: make([]questionGrade, 0, len(rec.Grades))}
		var total float64
		for _, g := range rec.Grades {
			if g.Index < 0 || g.Index >= len(hw.Questions) {
				return gradesOutput{}, fmt.Errorf("saved grade for question %d is outside the rubric", g.Index+1)
			}
			q := hw.Questions[g.Index]
			question := questionGrade{Number: g.Index + 1, Title: q.Title, Score: g.Score, Possible: q.TotalPoints, Feedback: g.Feedback}
			for _, note := range g.Annotations {
				if note.Note != "" {
					question.Annotations = append(question.Annotations, annotationComment{note.Part, note.Note, note.Deducted})
				}
			}
			total += g.Score
			grade.Questions = append(grade.Questions, question)
		}
		if len(rec.Grades) > 0 {
			score := grader.AdjustedScore(total, possible, hw.TotalPoints, rec.Adjustment)
			grade.Score = &score
		}
		out.Grades = append(out.Grades, grade)
		seen++
	}
	return out, nil
}
