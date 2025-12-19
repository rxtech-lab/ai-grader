import { Box, Text, useInput } from "ink";
import TextInput from "ink-text-input";
import { useState, useEffect, useMemo } from "react";
import { useAppContext } from "../../hooks/use-app-context";
import { useViewContext } from "../../hooks/use-view-context";
import { searchStudentsWithGrades } from "../../db/queries";
import { ViewFooter } from "./view-footer";

const DEBOUNCE_MS = 300;
const MAX_VISIBLE_ROWS = 30;

interface StudentWithGrades {
  student: { studentId: string; name: string };
  grades: { score: number; possibleScore: number; gradedAt: Date | null }[];
}

export function StudentListView() {
  const { dbRef } = useAppContext();
  const {
    selectedHomework,
    searchQuery,
    setSearchQuery,
    isSearching,
    setIsSearching,
    setSelectedStudentId,
    setState,
    studentListIndex,
    setStudentListIndex,
    studentListScrollOffset,
    setStudentListScrollOffset,
  } = useViewContext();
  const [debouncedQuery, setDebouncedQuery] = useState(searchQuery);
  const [studentsWithGrades, setStudentsWithGrades] = useState<StudentWithGrades[]>([]);

  // Debounce the search query
  useEffect(() => {
    if (searchQuery !== debouncedQuery) {
      setIsSearching(true);
      const timer = setTimeout(() => {
        setDebouncedQuery(searchQuery);
        setIsSearching(false);
      }, DEBOUNCE_MS);
      return () => clearTimeout(timer);
    } else {
      setIsSearching(false);
    }
  }, [searchQuery, debouncedQuery, setIsSearching]);

  // Fetch students with grades (async)
  useEffect(() => {
    const loadStudents = async () => {
      if (!dbRef.current || !selectedHomework) {
        setStudentsWithGrades([]);
        return;
      }
      const result = await searchStudentsWithGrades(
        dbRef.current,
        selectedHomework.id,
        debouncedQuery
      );
      setStudentsWithGrades(result);
    };
    loadStudents();
  }, [dbRef, selectedHomework, debouncedQuery]);

  // Calculate total scores and graded status
  const students = useMemo(() => {
    if (!selectedHomework) return [];

    return studentsWithGrades.map((sw) => {
      const totalScore = sw.grades.reduce((sum, g) => sum + g.score, 0);
      const totalPossible = sw.grades.reduce((sum, g) => sum + g.possibleScore, 0);
      const isGraded = sw.grades.every((g) => g.gradedAt !== null);
      const weightedScore = totalPossible > 0
        ? Math.round((totalScore / totalPossible) * selectedHomework.totalPoints * 10) / 10
        : 0;

      return {
        studentId: sw.student.studentId,
        name: sw.student.name,
        totalScore,
        totalPossible,
        weightedScore,
        isGraded,
      };
    });
  }, [studentsWithGrades, selectedHomework]);

  // Clamp selected index to valid bounds when students list changes
  useEffect(() => {
    if (students.length > 0 && studentListIndex >= students.length) {
      setStudentListIndex(students.length - 1);
    }
  }, [students.length, studentListIndex, setStudentListIndex]);

  // Auto-scroll to keep selected item visible
  useEffect(() => {
    if (studentListIndex < studentListScrollOffset) {
      setStudentListScrollOffset(studentListIndex);
    } else if (studentListIndex >= studentListScrollOffset + MAX_VISIBLE_ROWS) {
      setStudentListScrollOffset(studentListIndex - MAX_VISIBLE_ROWS + 1);
    }
  }, [studentListIndex, studentListScrollOffset, setStudentListScrollOffset]);

  // Handle keyboard navigation
  useInput((input, key) => {
    if (key.upArrow) {
      setStudentListIndex((prev) => Math.max(0, prev - 1));
    } else if (key.downArrow) {
      setStudentListIndex((prev) => Math.min(students.length - 1, prev + 1));
    } else if (key.return && students.length > 0) {
      const selected = students[studentListIndex];
      if (selected) {
        setSelectedStudentId(selected.studentId);
        setState("student_detail");
      }
    }
  });

  if (!selectedHomework) {
    return <Text color="red">No homework selected</Text>;
  }

  const title = `View Grades - ${selectedHomework.title}${isSearching ? " [Searching...]" : ""}`;

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">{title}</Text>

      {/* Table Header */}
      <Box marginTop={1} borderStyle="single" borderColor="gray" flexDirection="column">
        <Box>
          <Box width={3}>
            <Text dimColor> </Text>
          </Box>
          <Box width={20}>
            <Text bold>Name</Text>
          </Box>
          <Box width={15}>
            <Text bold>Total Score</Text>
          </Box>
          <Box width={12}>
            <Text bold>HW Score</Text>
          </Box>
          <Box width={10}>
            <Text bold>Graded</Text>
          </Box>
        </Box>

        {/* Table Rows */}
        <Box flexDirection="column" height={MAX_VISIBLE_ROWS} overflow="hidden">
          {students.length === 0 ? (
            <Box paddingY={1}>
              <Text color="yellow">
                {debouncedQuery
                  ? "No students match your search"
                  : "No graded students found for this homework"}
              </Text>
            </Box>
          ) : (
            students
              .slice(studentListScrollOffset, studentListScrollOffset + MAX_VISIBLE_ROWS)
              .map((student, i) => {
                const actualIndex = studentListScrollOffset + i;
                const isSelected = actualIndex === studentListIndex;
                return (
                  <Box key={student.studentId}>
                    <Box width={3}>
                      <Text color={isSelected ? "cyan" : undefined}>
                        {isSelected ? " >" : "  "}
                      </Text>
                    </Box>
                    <Box width={20}>
                      <Text
                        color={isSelected ? "cyan" : undefined}
                        bold={isSelected}
                      >
                        {student.name.slice(0, 18)}
                      </Text>
                    </Box>
                    <Box width={15}>
                      <Text color={isSelected ? "cyan" : undefined}>
                        {student.totalScore}/{student.totalPossible}
                      </Text>
                    </Box>
                    <Box width={12}>
                      <Text color={isSelected ? "cyan" : undefined}>
                        {student.weightedScore}/{selectedHomework.totalPoints}
                      </Text>
                    </Box>
                    <Box width={10}>
                      <Text color={student.isGraded ? "green" : "yellow"}>
                        {student.isGraded ? "Yes" : "No"}
                      </Text>
                    </Box>
                  </Box>
                );
              })
          )}
        </Box>
      </Box>

      {/* Search Input */}
      <Box marginTop={1}>
        <Text>Search: </Text>
        <TextInput
          value={searchQuery}
          onChange={setSearchQuery}
          placeholder="Type to search by name or ID..."
        />
      </Box>

      <Box marginTop={1}>
        <ViewFooter hint="Enter to view details" />
      </Box>
    </Box>
  );
}
