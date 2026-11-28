package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/storage"
)

const submissionsDir = "submissions"

// Discover the conventional submissions/hw1 folder beside submissions/hw1.yaml.
// A rubric reused across offerings requires an explicit path unless the file
// identifies the current offering.
func findSavedSubmissions(ctx context.Context, db *storage.Store, hw grader.Homework) map[string][]string {
	entries, err := os.ReadDir(submissionsDir)
	if err != nil {
		return nil
	}
	var folder string
	offeringSpecified := false
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !input.IsHomeworkFilename(entry.Name()) {
			continue
		}
		path := filepath.Join(submissionsDir, entry.Name())
		file, err := input.OpenHomework(path)
		if err != nil || file.Homework.ID != hw.ID || file.Homework.Title != hw.Title {
			continue
		}
		rubric := file.Homework
		if rubric.CourseNumber != "" && (!strings.EqualFold(rubric.CourseNumber, hw.CourseNumber) ||
			!strings.EqualFold(rubric.Term, hw.Term) || rubric.Year != hw.Year) {
			continue
		}
		candidate := strings.TrimSuffix(path, filepath.Ext(path))
		info, err := os.Lstat(candidate)
		if err != nil || !info.IsDir() {
			continue
		}
		if folder != "" && folder != candidate {
			return nil
		}
		folder = candidate
		offeringSpecified = offeringSpecified || rubric.CourseNumber != ""
	}
	if folder == "" {
		return nil
	}
	if !offeringSpecified {
		assignments, err := db.Homeworks(ctx)
		if err != nil {
			return nil
		}
		for _, assignment := range assignments {
			if assignment.ID == hw.ID && assignment.GradebookID() != hw.GradebookID() {
				return nil
			}
		}
	}
	files, _ := savedSubmissionFiles(folder)
	return files
}

func savedSubmissionFiles(path string) (map[string][]string, error) {
	subs, err := input.Submissions(path)
	if err != nil {
		return nil, err
	}
	files := make(map[string][]string, len(subs))
	for _, sub := range subs {
		files[sub.Student.ID] = sub.Files()
	}
	return files, nil
}

func (m *model) selectSavedSubmissionFiles(path string) tea.Cmd {
	ids := make(map[string]bool, len(m.records))
	for _, record := range m.records {
		ids[record.Student.ID] = true
	}
	return perform(m, "Finding submission files…", func(context.Context) (map[string][]string, error) {
		files, err := savedSubmissionFiles(path)
		if err != nil {
			return nil, err
		}
		for id := range files {
			if ids[id] {
				return files, nil
			}
		}
		return nil, errors.New("no submission filenames match a student in these saved grades")
	}, func(m *model, files map[string][]string) tea.Cmd {
		m.closeViewer()
		m.savedGradeFiles = files
		m.show(students)
		m.cursor = m.studentCursor
		return m.openReviewViewer()
	})
}
