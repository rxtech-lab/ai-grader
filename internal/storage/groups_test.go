package storage

import (
	"context"
	"reflect"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
)

func TestSharedSubmissionSavesAndReplacesOnlyItsMembers(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hw := grader.Homework{ID: "project", Title: "Project", GroupWork: true, TotalPoints: 5, Questions: []grader.Question{{Title: "Report", TotalPoints: 5}}}
	roster := []grader.Student{{Name: "Ada Lee", ID: "001"}, {Name: "Blair"}, {Name: "Chen", ID: "003"}, {Name: "Dia", ID: "004"}}
	class, err := db.CreateClass(ctx, "Section A", roster)
	if err != nil {
		t.Fatal(err)
	}
	sub := grader.Submission{Student: grader.Student{ID: "uploader", Name: "Portal account"}, Path: "Portal account_uploader.zip", AdditionalPaths: []string{"Portal account_uploader_notes.txt"}}
	if err := db.PrepareBatch(ctx, Batch{Homework: hw, ClassID: class.ID, Submissions: []grader.Submission{sub}}); err != nil {
		t.Fatal(err)
	}
	records, err := db.Records(ctx, hw.ID)
	if err != nil || len(records) != 0 {
		t.Fatalf("preparing the upload invented a member: %v, %v", records, err)
	}

	member := func(s grader.Student, points float64) grader.MemberResult {
		return grader.MemberResult{Student: s, Evidence: "team list, page 1", Feedback: "Individual feedback", Grades: []grader.Grade{{Index: 0, Score: points, Feedback: "Rubric feedback"}}}
	}
	// The PDF names Ada without an ID. The roster supplies her official ID.
	result := grader.Result{Members: []grader.MemberResult{member(grader.Student{Name: "Lee, Ada"}, 5), member(roster[1], 0)}, Usage: grader.Usage{Model: "test", InputTokens: 12}}
	book, err := db.SaveGroup(ctx, hw, sub, class.ID, result)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range book.Records {
		if !reflect.DeepEqual(record.SubmissionPaths, sub.Files()) {
			t.Fatalf("group member files %v", record.SubmissionPaths)
		}
	}
	rows := book.Class.ExportRows(book.Records, true)
	if len(rows) != 2 || rows[0].Student != roster[0] || rows[1].Student.DisplayID() != "" || !rows[1].Complete || rows[1].Grades[0].Score != 0 || rows[1].Feedback != "Individual feedback" || rows[1].MemberEvidence != result.Members[1].Evidence || !rows[0].HasUsage || rows[1].HasUsage {
		t.Fatalf("individual rows or usage: %+v", rows)
	}
	if len(book.Class.ExportRows(book.Records, false)) != len(roster) {
		t.Fatal("wrong all-students export")
	}

	other := grader.Submission{Path: "Team Blue.pdf"}
	_, err = db.SaveGroup(ctx, hw, other, class.ID, grader.Result{Members: []grader.MemberResult{member(roster[3], 3)}})
	if err != nil {
		t.Fatal(err)
	}
	before, err := db.Gradebook(ctx, hw.ID)
	if err != nil {
		t.Fatal(err)
	}
	revised := grader.Result{Members: []grader.MemberResult{member(roster[0], 4), member(roster[2], 2)}, Usage: grader.Usage{Model: "retry", InputTokens: 7}}
	for _, bad := range []grader.Result{
		{Members: []grader.MemberResult{member(roster[0], 5), member(roster[3], 0)}},
		{Members: []grader.MemberResult{member(roster[0], 5), member(grader.Student{ID: "001", Name: "Dia"}, 0)}},
		{Members: []grader.MemberResult{member(roster[0], 5), member(grader.Student{Name: "Unknown"}, 0)}},
		{Members: []grader.MemberResult{member(roster[0], 5), member(roster[2], 6)}},
	} {
		if _, err := db.SaveGroup(ctx, hw, sub, class.ID, bad); err == nil {
			t.Fatalf("accepted conflicting or invalid group %+v", bad)
		}
	}
	// Fail the final usage insert after membership changes and question writes.
	if _, err := db.db.Exec(`CREATE TRIGGER reject_usage BEFORE INSERT ON usage BEGIN SELECT RAISE(ABORT,'failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveGroup(ctx, hw, sub, class.ID, revised); err == nil {
		t.Fatal("expected transactional failure")
	}
	after, err := db.Gradebook(ctx, hw.ID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("failed regrade changed gradebook: %+v, %v", after, err)
	}
	if _, err := db.db.Exec("DROP TRIGGER reject_usage"); err != nil {
		t.Fatal(err)
	}
	book, err = db.SaveGroup(ctx, hw, sub, class.ID, revised)
	if err != nil {
		t.Fatal(err)
	}
	rows = book.Class.ExportRows(book.Records, false)
	if len(rows) != 4 || rows[0].Grades[0].Score != 4 || rows[0].Usage != revised.Usage || rows[1].Complete || len(rows[1].Grades) != 0 || rows[2].Grades[0].Score != 2 || rows[3].Grades[0].Score != 3 {
		t.Fatalf("membership correction affected the wrong people: %+v", rows)
	}
}

func TestGroupEvidenceWithoutClassCanSupplyAnIDOnRegrade(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hw := grader.Homework{ID: "project", Title: "Project", GroupWork: true, Questions: []grader.Question{{Title: "Report", TotalPoints: 5}}}
	sub := grader.Submission{Path: "Team A.pdf"}
	if err := db.Prepare(ctx, hw, []grader.Submission{sub}); err != nil {
		t.Fatal(err)
	}
	result := grader.Result{Members: []grader.MemberResult{
		{Student: grader.Student{Name: "Ada"}, Evidence: "cover p. 1", Grades: []grader.Grade{{Index: 0, Score: 4}}},
		{Student: grader.Student{Name: "Bo"}, Evidence: "cover p. 1", Grades: []grader.Grade{{Index: 0, Score: 4}}},
	}}
	book, err := db.SaveGroup(ctx, hw, sub, 0, result)
	if err != nil || len(book.Records) != 2 || book.Records[0].Student.DisplayID() != "" || book.Records[1].Grades[0].Score != 4 {
		t.Fatalf("names-only group: %+v, %v", book, err)
	}
	if err := db.UpdateScore(ctx, hw.ID, book.Records[0].Student.ID, 0, 3); err != nil {
		t.Fatal(err)
	}
	result.Members[0].Student.ID = "0007"
	if _, err := db.SaveGroup(ctx, hw, grader.Submission{Path: "Team B.zip"}, 0, grader.Result{Members: result.Members[:1]}); err == nil {
		t.Fatal("created a second identity for a names-only member of another team")
	}
	book, err = db.SaveGroup(ctx, hw, sub, 0, result)
	if err != nil || len(book.Records) != 2 || book.Records[0].Student.ID != "0007" || book.Records[1].Student.DisplayID() != "" {
		t.Fatalf("could not correct the missing ID: %+v, %v", book, err)
	}
}

func TestMembershipCannotChangeSavedMarksOrClaimAnotherTeam(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hw := grader.Homework{ID: "final", Title: "Project", GroupWork: true, TotalPoints: 10, Questions: []grader.Question{{Title: "Technical", TotalPoints: 5}, {Title: "Report", TotalPoints: 5}}}
	if err := db.Prepare(ctx, hw, nil); err != nil {
		t.Fatal(err)
	}
	sub := grader.Submission{Path: "Team_A.pdf"}
	people := func(ids ...string) grader.Result {
		var r grader.Result
		for _, id := range ids {
			r.Members = append(r.Members, grader.MemberResult{Student: grader.Student{ID: id, Name: id}, Evidence: "byline", Grades: []grader.Grade{{Index: 0, Score: 4}}, Feedback: "ignore this"})
		}
		return r
	}
	before, err := db.SaveGroupMembership(ctx, hw, sub, 0, people("1", "2"))
	if err != nil || len(before.Records) != 2 || len(before.Records[0].Grades) > 0 || before.Records[0].Feedback != "" {
		t.Fatalf("membership must ignore grades: %+v, %v", before, err)
	}
	if _, err := db.SaveGroupMembership(ctx, hw, grader.Submission{Path: "Team_B.pdf"}, 0, people("3", "2")); err == nil {
		t.Fatal("credited the same member twice")
	}
	if _, err := db.SaveGroupMembership(ctx, hw, sub, 0, people("1", "3")); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateScore(ctx, hw.ID, "3", 1, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveGroupMembership(ctx, hw, sub, 0, people("1", "2")); err == nil {
		t.Fatal("membership correction removed a partially graded member")
	}
	after, err := db.Records(ctx, hw.ID)
	if err != nil || len(after) != 2 || after[1].Student.ID != "3" || len(after[1].Grades) != 1 || after[1].Grades[0].Score != 0 || after[1].Complete {
		t.Fatalf("protected partial mark: %+v, %v", after, err)
	}
	scores := people("1", "3")
	for i := range scores.Members {
		scores.Members[i].Grades = []grader.Grade{{Index: 1, Score: 4}, {Index: 0, Score: 3}}
	}
	if _, err := db.SavePendingGroup(ctx, hw, sub, 0, grader.Result{Members: scores.Members[:1]}); err == nil {
		t.Fatal("grading pending work dropped a saved member")
	}
	book, err := db.SavePendingGroup(ctx, hw, sub, 0, scores)
	if err != nil || len(book.Records) != 2 || !book.Records[0].Complete || !book.Records[1].Complete ||
		book.Records[0].Grades[1].Score != 4 || book.Records[1].Grades[0].Score != 3 || book.Records[1].Grades[1].Score != 0 {
		t.Fatalf("pending work must fill only missing question scores: %+v, %v", book.Records, err)
	}
}

func TestGroupNameUpgradeKeepsExistingMembership(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hw := grader.Homework{ID: "final", Title: "Project", GroupWork: true, TotalPoints: 5, Questions: []grader.Question{{Title: "Report", TotalPoints: 5}}}
	sub := grader.Submission{Path: "Group_7.pdf"}
	if err := db.Prepare(ctx, hw, nil); err != nil {
		t.Fatal(err)
	}
	result := grader.Result{Members: []grader.MemberResult{{Student: grader.Student{ID: "0042"}, Evidence: "cover", Grades: []grader.Grade{{Index: 0, Score: 3.5}}}}}
	if _, err := db.SaveGroup(ctx, hw, sub, 0, result); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{"DROP TABLE grade_adjustments", "DROP TABLE deleted_enrollments", "DROP TABLE group_display_names", "DROP TABLE class_student_overrides", "ALTER TABLE group_submission_members DROP COLUMN group_name", "DELETE FROM grader_migrations WHERE version>=6"} {
		if _, err := db.db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if versions, err := db.Migrate(ctx, false); err != nil || len(versions) != 4 || versions[0] != 6 || versions[1] != 7 || versions[2] != 8 || versions[3] != 9 {
		t.Fatalf("upgrade from v5: %v %v", versions, err)
	}
	records, err := db.Records(ctx, hw.ID)
	if err != nil || len(records) != 1 || records[0].GroupKey != sub.GroupKey() || records[0].GroupName != "" || records[0].MemberEvidence != "cover" || !records[0].Complete || records[0].Grades[0].Score != 3.5 {
		t.Fatalf("lost group after upgrade: %+v, %v", records, err)
	}
}

func TestAttachUploadRequiresEntireTeamAndPreservesMarks(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hw := grader.Homework{ID: "project", Title: "Project", GroupWork: true, TotalPoints: 5, Questions: []grader.Question{{Title: "Work", TotalPoints: 5}}}
	sub := grader.Submission{Path: "team.pdf"}
	if err := db.PrepareBatch(ctx, Batch{Homework: hw}); err != nil {
		t.Fatal(err)
	}
	result := grader.Result{GroupName: "Blue"}
	for i, id := range []string{"Ada", "Bo"} {
		result.Members = append(result.Members, grader.MemberResult{Student: grader.Student{ID: id}, Evidence: "Page 1", Grades: []grader.Grade{{Index: 0, Score: float64(i)}}, Feedback: "Saved feedback"})
	}
	before, err := db.SaveGroup(ctx, hw, sub, 0, result)
	if err != nil {
		t.Fatal(err)
	}
	for i := range result.Members {
		result.Members[i].Grades = nil
		result.Members[i].Feedback = ""
	}
	sub.AdditionalPaths = []string{"notes.txt"}
	for _, bad := range []grader.Result{{Members: result.Members[:1]}, {GroupName: "Red", Members: result.Members}} {
		if _, err := db.AttachGroupUpload(ctx, hw, sub, 0, bad); err == nil {
			t.Fatalf("accepted conflicting upload %+v", bad)
		}
	}
	after, err := db.AttachGroupUpload(ctx, hw, sub, 0, result)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range after.Records {
		before.Records[i].SubmissionPaths = sub.Files()
		if !reflect.DeepEqual(r, before.Records[i]) {
			t.Fatalf("unexpected change: %+v", r)
		}
	}
	other := grader.Submission{Path: "other.pdf", AdditionalPaths: []string{"other-notes.txt"}}
	otherTeam := grader.Result{Members: []grader.MemberResult{{Student: grader.Student{ID: "Cy"}, Evidence: "Roster"}}}
	if _, err := db.SaveGroupMembership(ctx, hw, other, 0, otherTeam); err != nil {
		t.Fatal(err)
	}
	for _, file := range other.Files() {
		sub.AdditionalPaths = []string{"notes.txt", file}
		if _, err := db.AttachGroupUpload(ctx, hw, sub, 0, result); err == nil {
			t.Fatalf("linked another team's upload %q", file)
		}
	}
}
