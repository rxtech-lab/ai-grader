package input

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

// RosterCSV contains the imported students and any shared course metadata.
type RosterCSV struct {
	Members      []grader.Student
	ClassHint    string
	CourseNumber string
	Term         roster.Term
	Year         int
}

type rosterHint struct {
	value string
	mixed bool
}

func (h *rosterHint) add(value string) {
	if value == "" {
		return
	}
	if h.value == "" {
		h.value = value
	} else if !strings.EqualFold(h.value, value) {
		h.mixed = true
	}
}

func (h rosterHint) common() string {
	if h.mixed {
		return ""
	}
	return h.value
}

// ReadRoster reads a UTF-8 roster CSV and extracts student and course information.
func ReadRoster(path string) (RosterCSV, error) {
	path, err := ExpandHome(path)
	if err != nil {
		return RosterCSV{}, err
	}
	if !strings.EqualFold(filepath.Ext(path), ".csv") {
		return RosterCSV{}, errors.New("choose a roster .csv file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return RosterCSV{}, err
	}
	if !utf8.Valid(data) {
		return RosterCSV{}, errors.New("save the roster CSV using UTF-8")
	}
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff"))))
	first, err := reader.Read()
	if err == io.EOF {
		return RosterCSV{}, errors.New("the roster CSV is empty")
	}
	if err != nil {
		return RosterCSV{}, err
	}
	name, given, family, id, email := -1, -1, -1, -1, -1
	class, course, term, year := -1, -1, -1, -1
	for i, header := range first {
		key := strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, header)
		switch key {
		case "name", "fullname", "student", "studentname", "studentfullname":
			name = i
		case "firstname", "givenname":
			given = i
		case "lastname", "surname", "familyname":
			family = i
		case "studentid", "studentnumber", "studentno":
			id = i
		case "id":
			if id < 0 {
				id = i
			}
		case "email", "emailaddress", "studentemail", "studentemailaddress", "primaryemail":
			email = i
		case "class", "classname", "course", "coursename", "section":
			class = i
		case "coursenumber", "coursecode", "classnumber", "classcode", "subjectcode", "catalognumber":
			course = i
		case "term", "semester", "academicterm":
			term = i
		case "year", "academicyear", "calendaryear":
			year = i
		}
	}
	var result RosterCSV
	ids, namesOnly := map[string]bool{}, map[string]bool{}
	var classHint, courseHint, termHint, yearHint rosterHint
	add := func(row []string, line int) error {
		field := func(i int) string {
			if i < 0 {
				return ""
			}
			return strings.TrimSpace(row[i])
		}
		member := grader.Student{
			ID: field(id), Name: field(name), FirstName: field(given), LastName: field(family), Email: field(email),
		}
		if member.Name == "" {
			member.Name = strings.TrimSpace(member.FirstName + " " + member.LastName)
		}
		if member.Name == "" {
			return fmt.Errorf("CSV row %d needs a student name", line)
		}
		if member.ID != "" {
			if ids[member.ID] {
				return fmt.Errorf("CSV row %d repeats student ID %q", line, member.ID)
			}
			ids[member.ID] = true
		} else {
			key := strings.ToLower(strings.Join(strings.Fields(member.Name), " "))
			if namesOnly[key] {
				return fmt.Errorf("CSV row %d repeats %q; include student IDs to distinguish these students", line, member.Name)
			}
			namesOnly[key] = true
		}
		classHint.add(field(class))
		courseHint.add(field(course))
		termHint.add(field(term))
		yearHint.add(field(year))
		result.Members = append(result.Members, member)
		return nil
	}
	if name == -1 && (given == -1 || family == -1) {
		if len(first) != 1 || id != -1 || email != -1 || class != -1 || course != -1 || term != -1 || year != -1 || given != -1 || family != -1 {
			return RosterCSV{}, errors.New("use a Name column or First Name and Last Name columns, or one name per line")
		}
		name = 0
		if err := add(first, 1); err != nil {
			return RosterCSV{}, err
		}
	}
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return RosterCSV{}, err
		}
		line, _ := reader.FieldPos(0)
		if err := add(row, line); err != nil {
			return RosterCSV{}, err
		}
	}
	if len(result.Members) == 0 {
		return RosterCSV{}, errors.New("the roster CSV contains no students")
	}
	result.ClassHint = classHint.common()
	result.CourseNumber = courseHint.common()
	result.Term, _ = roster.ParseTerm(termHint.common())
	if parsed, err := strconv.Atoi(yearHint.common()); err == nil && parsed >= 1000 && parsed <= 9999 {
		result.Year = parsed
	}
	return result, nil
}
