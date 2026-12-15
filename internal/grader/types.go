// Package grader contains the shared assignment and grading data model.
package grader

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Homework defines the rubric and gradebook identity of an assignment.
type Homework struct {
	ID           string     `json:"id" yaml:"id"`
	Title        string     `json:"title" yaml:"title"`
	DisplayTitle string     `json:"-" yaml:"-"` // Optional gradebook name, independent of the source rubric.
	Description  string     `json:"description" yaml:"description"`
	Questions    []Question `json:"questions" yaml:"questions"`
	TotalPoints  float64    `json:"totalPoints" yaml:"totalPoints"`
	GroupWork    bool       `json:"groupWork,omitempty" yaml:"groupWork,omitempty"`
	CourseNumber string     `json:"courseNumber,omitempty" yaml:"courseNumber,omitempty"`
	Term         string     `json:"term,omitempty" yaml:"term,omitempty"`
	Year         int        `json:"year,omitempty" yaml:"year,omitempty"`
	ClassID      int64      `json:"-" yaml:"-"` // Local roster identity.
	RecordID     string     `json:"-" yaml:"-"` // Physical key of a stored homework, including legacy rows.
}

// GradebookID identifies a homework within one class offering. A portable
// rubric can keep its original ID when reused in a different offering.
func (h Homework) GradebookID() string {
	if h.RecordID != "" {
		return h.RecordID
	}
	if h.ClassID != 0 {
		return "\x1foffering/" + strconv.FormatInt(h.ClassID, 10) + "/" + h.ID
	}
	return h.ID
}

// GradebookTitle returns the display title for use in a gradebook.
func (h Homework) GradebookTitle() string {
	if h.DisplayTitle != "" {
		return h.DisplayTitle
	}
	return h.Title
}

// Question defines one rubric criterion and its possible points.
type Question struct {
	Title       string     `json:"title" yaml:"title"`
	Description string     `json:"description" yaml:"description"`
	Options     []string   `json:"options,omitempty" yaml:"options,omitempty"`
	Answer      string     `json:"answer,omitempty" yaml:"answer,omitempty"`
	Questions   []Question `json:"questions,omitempty" yaml:"questions,omitempty"`
	TotalPoints float64    `json:"totalPoints" yaml:"totalPoints"`
}

// Student identifies a roster member or a student discovered from a submission.
type Student struct {
	ID        string `json:"studentId"`
	Name      string `json:"name"`
	FirstName string `json:"firstName,omitempty"`
	LastName  string `json:"lastName,omitempty"`
	Email     string `json:"email,omitempty"`
}

// An evidenced name can be graded without inventing an official student ID.
// Scope its database key to the homework and keep it out of displays and exports.
const nameKeyPrefix = "\x1fgroup-name/"

// NameOnlyID derives a student ID from the homework and normalized name.
func NameOnlyID(homeworkID, normalizedName string) string {
	return nameKeyPrefix + strconv.Quote(homeworkID) + "/" + normalizedName
}

// DisplayID returns the student ID suitable for display.
func (s Student) DisplayID() string {
	if strings.HasPrefix(s.ID, nameKeyPrefix) {
		return ""
	}
	return s.ID
}

// CanvasLateMarker identifies the late marker added by Canvas submission exports.
const CanvasLateMarker = "LATE"

// Submission holds a discovered hand-in and any earlier attempts.
type Submission struct {
	Student         Student
	Path            string // First upload, also used by single-file callers.
	AdditionalPaths []string
	ContentIDs      map[string]string `json:"-"` // Fingerprints of locally discovered group uploads.
	CanvasLate      bool              // The current submission has a Canvas late upload.
	AttemptNumber   int
	ModifiedAt      time.Time
	EarlierAttempts []SubmissionAttempt
}

// SubmissionAttempt describes one version of a hand-in.
type SubmissionAttempt struct {
	Number     int
	Paths      []string
	ModifiedAt time.Time
	CanvasLate bool
}

// Files returns the primary and related files for the current hand-in.
func (s Submission) Files() []string {
	if s.Path == "" {
		return s.AdditionalPaths
	}
	return append([]string{s.Path}, s.AdditionalPaths...)
}

// UploadLabels uses the shortest distinct path suffix when two uploads in the
// same hand-in share a filename. The model and viewer must use identical keys.
func UploadLabels(paths []string) []string {
	labels, dirs := make([]string, len(paths)), make([]string, len(paths))
	for i, p := range paths {
		labels[i], dirs[i] = filepath.Base(p), filepath.Dir(p)
	}
	for {
		counts := make(map[string]int, len(paths))
		for _, label := range labels {
			counts[label]++
		}
		changed := false
		for i, label := range labels {
			if counts[label] > 1 && dirs[i] != "." && filepath.Dir(dirs[i]) != dirs[i] {
				labels[i], dirs[i] = filepath.Base(dirs[i])+"/"+label, filepath.Dir(dirs[i])
				changed = true
			}
		}
		if !changed {
			return labels
		}
	}
}

// GroupKey returns the cleaned path of the primary file. Discovery supplies
// absolute paths, so the key is stable even if a class is attached later.
func (s Submission) GroupKey() string {
	return filepath.Clean(s.Path)
}

// Grade records the score, feedback, and any PDF annotations for one criterion.
type Grade struct {
	Index       int            `json:"index"`
	Score       float64        `json:"score"`
	Feedback    string         `json:"feedback"`
	Annotations PDFAnnotations `json:"annotations,omitempty"`
}

// LossComment preserves question feedback and includes the itemized PDF notes
// when they account for the loss or are the only available explanation.
func (g Grade) LossComment(possible float64) string {
	lost := possible - g.Score
	feedback := strings.TrimSpace(g.Feedback)
	if strings.EqualFold(strings.TrimRight(feedback, ".!"), "Full credit") {
		feedback = ""
	}
	var marked float64
	var reasons []string
	shown := make(map[string]bool)
	for _, mark := range g.Annotations {
		note := strings.TrimSpace(mark.Note)
		if mark.Deducted == nil || *mark.Deducted <= 0 || note == "" {
			continue
		}
		marked += *mark.Deducted
		label := fmt.Sprintf("−%g", *mark.Deducted)
		if mark.Part != "" {
			label += " · " + mark.Part
		}
		reason := label + "  " + note
		reasons = append(reasons, reason)
		shown[note], shown[reason] = true, true
	}
	if len(reasons) == 0 || marked > lost+1e-8 || (feedback != "" && math.Abs(marked-lost) >= 1e-8) {
		return feedback
	}
	if shown[feedback] {
		return strings.Join(reasons, "\n")
	}
	var extra []string
	for _, line := range strings.Split(feedback, "\n") {
		if line = strings.TrimSpace(line); line != "" && !shown[line] {
			extra = append(extra, line)
		}
	}
	return strings.Join(append(extra, reasons...), "\n")
}

// LossLabel formats the deduction from the possible points.
func (g Grade) LossLabel(possible float64) string {
	lost := possible - g.Score
	unit := "points"
	if math.Abs(lost-1) < 1e-8 {
		unit = "point"
	}
	return fmt.Sprintf("%s %s deducted", strconv.FormatFloat(math.Round(lost*1e9)/1e9, 'f', -1, 64), unit)
}

// PDFAnnotations holds the page marks for a question across files and pages.
type PDFAnnotations []PDFAnnotation

// UnmarshalJSON accepts both the current list and the single mark stored by older gradebooks.
func (a *PDFAnnotations) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '{' {
		var note PDFAnnotation
		if err := json.Unmarshal(data, &note); err != nil {
			return err
		}
		*a = PDFAnnotations{note}
		return nil
	}
	return json.Unmarshal(data, (*[]PDFAnnotation)(a))
}

// PDFAnnotation describes a mark and any deduction on a page of a submission.
type PDFAnnotation struct {
	File      string     `json:"file"`
	Page      int        `json:"page"`
	Note      string     `json:"note,omitempty"`
	Part      string     `json:"part,omitempty"` // Printed rubric or answer label, e.g. "(b)(ii)".
	Quote     string     `json:"quote,omitempty"`
	TextStart *int       `json:"textStart,omitempty"` // UTF-16 offset in the extracted or plain text.
	Bounds    *PDFBounds `json:"bounds,omitempty"`
	Deducted  *float64   `json:"deducted,omitempty"` // Omitted when the rubric has no separate point allocation.
}

// PDFBounds uses fractions of the displayed crop box, measured from the top left.
type PDFBounds struct {
	Left   float64 `json:"left"`
	Top    float64 `json:"top"`
	Right  float64 `json:"right"`
	Bottom float64 `json:"bottom"`
}

// Valid reports whether the bounds form a valid annotation rectangle.
func (b PDFBounds) Valid() bool {
	return b.Left >= 0 && b.Left < b.Right && b.Right <= 1 && b.Top >= 0 && b.Top < b.Bottom && b.Bottom <= 1
}

// Usage records model token usage during grading.
type Usage struct {
	Model               string  `json:"model"`
	InputTokens         int     `json:"inputTokens"`
	OutputTokens        int     `json:"outputTokens"`
	CacheReadTokens     int     `json:"cacheReadTokens"`
	CacheCreationTokens int     `json:"cacheCreationTokens"`
	TotalCostUSD        float64 `json:"totalCostUsd"`
}

// Result contains the grades and feedback returned for a submission.
type Result struct {
	Grades    []Grade        `json:"grades"`
	Feedback  string         `json:"feedback"`
	Usage     Usage          `json:"usage"`
	GroupName string         `json:"groupName,omitempty"` // Optional evidenced team name or number.
	Members   []MemberResult `json:"members,omitempty"`
}

// MemberResult contains the grading details specific to one group member.
type MemberResult struct {
	Student  Student `json:"student"`
	Evidence string  `json:"evidence"`
	Grades   []Grade `json:"grades"`
	Feedback string  `json:"feedback"`
}

// Record is a persisted grading result for a student.
type Record struct {
	Adjustment       float64
	AdjustmentReason string
	SubmissionPaths  []string `json:"-"` // Ordered uploads used to produce the saved grade.
	Student          Student
	Grades           []Grade // Stored scores and feedback, in rubric order. Empty ungraded placeholders are omitted.
	Feedback         string
	Usage            Usage
	HasUsage         bool
	Complete         bool
	GroupKey         string // Shared submission that supplied this grade.
	GroupFile        string
	GroupName        string
	MemberEvidence   string
}

// AdjustedScore applies instructor points in homework units before any optional
// report normalization. Bonuses may exceed the maximum.
func AdjustedScore(raw, possible, maximum, adjustment float64) float64 {
	base := ScaleScore(raw, possible, maximum)
	if adjustment == 0 {
		return base
	}
	return roundPoints(max(0, base+adjustment))
}

// ScaleScore converts raw question points to the homework or report maximum.
func ScaleScore(total, possible, maximum float64) float64 {
	if possible <= 0 {
		return 0
	}
	return roundPoints(total / possible * maximum)
}

func roundPoints(score float64) float64 {
	if math.Abs(score) < 1e14 {
		return math.Round(score*100) / 100
	}
	return score
}

func validPoints(points float64) bool {
	return !math.IsNaN(points) && !math.IsInf(points, 0) && points >= 0
}

// Validate checks that the homework defines a valid grading rubric.
func (h Homework) Validate() error {
	if strings.TrimSpace(h.ID) == "" || strings.TrimSpace(h.Title) == "" {
		return fmt.Errorf("homework needs an ID and title")
	}
	if strings.ContainsRune(h.ID, '\x1f') {
		return fmt.Errorf("homework ID contains a reserved character")
	}
	if h.CourseNumber != "" || h.Term != "" || h.Year != 0 {
		term := strings.ToLower(strings.TrimSpace(h.Term))
		if strings.TrimSpace(h.CourseNumber) == "" || h.Year < 1000 || h.Year > 9999 ||
			(term != "fall" && term != "spring" && term != "summer" && term != "winter") {
			return fmt.Errorf("choose a course number, Fall, Spring, Summer or Winter, and a four-digit year")
		}
	}
	if !validPoints(h.TotalPoints) || len(h.Questions) == 0 {
		return fmt.Errorf("homework needs a nonnegative point total and at least one question")
	}
	return validateQuestions(h.Questions)
}

func validateQuestions(questions []Question) error {
	for i, q := range questions {
		if strings.TrimSpace(q.Title) == "" || !validPoints(q.TotalPoints) {
			return fmt.Errorf("question %d needs a title and nonnegative points", i+1)
		}
		if err := validateQuestions(q.Questions); err != nil {
			return fmt.Errorf("question %d: %w", i+1, err)
		}
	}
	return nil
}

// Validate checks the result against the homework rubric.
func (r Result) Validate(hw Homework) error {
	if !hw.GroupWork {
		if len(r.Members) > 0 {
			return fmt.Errorf("individual homework returned group grades")
		}
		return validateGrades(hw, r.Grades)
	}
	if err := r.ValidateMembership(); err != nil {
		return err
	}
	for _, member := range r.Members {
		if err := validateGrades(hw, member.Grades); err != nil {
			return fmt.Errorf("group member %s %s: %w", member.Student.Name, member.Student.ID, err)
		}
	}
	return nil
}

// ValidateMembership checks the evidence and identities shared by membership
// discovery and group grading. Only a graded result also requires scores.
func (r Result) ValidateMembership() error {
	if utf8.RuneCountInString(r.GroupName) > 120 || strings.ContainsFunc(r.GroupName, unicode.IsControl) {
		return fmt.Errorf("group name must be a single line of at most 120 characters")
	}
	if len(r.Members) == 0 {
		return &GroupQuestion{Reason: "Who belongs to this team? Include the students’ full names or roster IDs."}
	}
	if len(r.Grades) != 0 {
		return fmt.Errorf("group homework requires an individual result for each identified member")
	}
	ids := map[string]bool{}
	for _, member := range r.Members {
		s := member.Student
		s.ID = strings.TrimSpace(s.ID)
		if strings.TrimSpace(s.Name) == "" && s.ID == "" {
			return fmt.Errorf("group member needs an evidenced name or student ID")
		}
		if s.ID != s.DisplayID() || (s.ID != "" && ids[s.ID]) {
			return fmt.Errorf("invalid or repeated group member ID %q", s.ID)
		}
		ids[s.ID] = true
		if strings.TrimSpace(member.Evidence) == "" {
			return fmt.Errorf("missing membership evidence for %s %s", s.Name, s.ID)
		}
	}
	return nil
}

func validateGrades(hw Homework, grades []Grade) error {
	if len(grades) != len(hw.Questions) {
		return fmt.Errorf("expected %d grades, got %d", len(hw.Questions), len(grades))
	}
	seen := make(map[int]bool, len(grades))
	for _, g := range grades {
		if g.Index < 0 || g.Index >= len(hw.Questions) || seen[g.Index] {
			return fmt.Errorf("invalid or repeated question index %d", g.Index)
		}
		if !validPoints(g.Score) || g.Score > hw.Questions[g.Index].TotalPoints {
			return fmt.Errorf("question %d score must be between 0 and %g", g.Index+1, hw.Questions[g.Index].TotalPoints)
		}
		seen[g.Index] = true
	}
	return nil
}

// GroupQuestion is an actionable request for instructor input.
type GroupQuestion struct{ Reason string }

func (q *GroupQuestion) Error() string {
	return q.Reason
}
