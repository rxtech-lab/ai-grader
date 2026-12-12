package roster

import (
	"fmt"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
)

// ResolveGroup reconciles only people the agent actually found in the shared
// work. A unique official name can identify a non-uploader even with no ID.
func (c Class) ResolveGroup(hwID, groupKey string, members []grader.MemberResult, existing []grader.Record) ([]grader.Student, map[string]int, error) {
	var students []grader.Student
	matches := map[string]int{}
	seenPositions := map[int]bool{}
	byPosition := map[int]string{}
	for id, pos := range c.Matches {
		byPosition[pos] = id
	}
	seenIDs, seenNames := map[string]bool{}, map[string]bool{}
	for _, member := range members {
		s := member.Student
		s.Name, s.ID = strings.TrimSpace(s.Name), strings.TrimSpace(s.ID)
		if c.ID != 0 {
			pos, err := c.groupPosition(s)
			if err != nil {
				return nil, nil, err
			}
			official := c.Members[pos]
			if seenPositions[pos] {
				return nil, nil, fmt.Errorf("group repeats class member %q", official.Name)
			}
			seenPositions[pos] = true
			s.Name = official.Name
			if official.ID != "" {
				s.ID = official.ID
			}
			if previous := byPosition[pos]; previous != "" {
				// Preserve an established gradebook identity. A later reference
				// can supply a real ID for a previously names-only member.
				prior := grader.Student{ID: previous}
				if prior.DisplayID() != "" || s.ID == "" {
					s.ID = previous
				}
			}
			if s.ID == "" {
				s.ID = grader.NameOnlyID(hwID, nameKey(s.Name))
			}
			matches[s.ID] = pos
		} else {
			id, err := groupMemberID(hwID, groupKey, s, existing)
			if err != nil {
				return nil, nil, err
			}
			s.ID = id
		}
		key := nameKey(s.Name)
		onlyName := s.DisplayID() == ""
		priorOnlyName, seen := seenNames[key]
		if seenIDs[s.ID] || (seen && key != "" && (onlyName || priorOnlyName)) {
			return nil, nil, fmt.Errorf("duplicate or ambiguous group member %q; check the names and IDs in the group reference", s.Name)
		}
		seenIDs[s.ID], seenNames[key] = true, onlyName
		if s.Name == "" {
			s.Name = s.ID
		}
		students = append(students, s)
	}
	return students, matches, nil
}

func groupMemberID(hwID, groupKey string, student grader.Student, existing []grader.Record) (string, error) {
	key := nameKey(student.Name)
	if key == "" && student.ID == "" {
		return "", fmt.Errorf("supply a student ID for %q", student.Name)
	}
	id := student.ID
	for _, record := range existing {
		if key == "" || nameKey(record.Student.Name) != key {
			continue
		}
		if student.ID != "" {
			if record.Student.DisplayID() == "" && record.GroupKey != groupKey {
				return "", fmt.Errorf("%q also has a names-only grade from %q; clarify that membership first", student.Name, record.GroupFile)
			}
			continue
		}
		if id != "" {
			return "", fmt.Errorf("multiple students match %q; include their student IDs in the group reference", student.Name)
		}
		id = record.Student.ID
	}
	if id == "" {
		id = grader.NameOnlyID(hwID, key)
	}
	return id, nil
}

func (c Class) groupPosition(s grader.Student) (int, error) {
	byID, byName := -1, -1
	name := nameKey(s.Name)
	for i, member := range c.Members {
		if s.ID != "" && member.ID == s.ID {
			byID = i
		}
		if name != "" && nameKey(member.Name) == name {
			if byName == -1 {
				byName = i
			} else {
				byName = -2 // Duplicate names need an ID.
			}
		}
	}
	if byID < 0 && s.ID != "" {
		if i, ok := c.Matches[s.ID]; ok {
			byID = i
		} else if i, ok := c.Aliases[s.ID]; ok {
			byID = i
		}
	}
	if byID >= 0 && (name == "" || nameKey(c.Members[byID].Name) == name) {
		return byID, nil
	}
	// An otherwise unknown report ID can be a campus ID rather than the
	// Canvas key. Never override an ID that points to a different member.
	if byID < 0 && byName >= 0 {
		return byName, nil
	}
	return -1, fmt.Errorf("cannot uniquely match %q (ID %q) to class %q; check the group reference and class roster", s.Name, s.ID, c.Name)
}
