import { Box, Text } from "ink";
import SelectInput from "ink-select-input";
import { useMemo } from "react";
import { useAppContext } from "../../hooks/use-app-context";
import { useViewContext } from "../../hooks/use-view-context";
import {
  getStudent,
  getStudentGrades,
  getHomeworkFeedback,
  getQuestionsByHomework,
} from "../../db/queries";
import { ViewFooter } from "./view-footer";
import { ScrollableBox } from "../scrollable-box";

interface QuestionItem {
  label: string;
  value: number;
}

export function StudentDetailView() {
  const { dbRef } = useAppContext();
  const {
    selectedHomework,
    selectedStudentId,
    setSelectedQuestionIndex,
    setOriginalScore,
    setMaxScore,
    setState,
  } = useViewContext();

  // Get student info
  const student = useMemo(() => {
    if (!dbRef.current || !selectedStudentId) return null;
    return getStudent(dbRef.current, selectedStudentId);
  }, [dbRef, selectedStudentId]);

  // Get homework feedback
  const feedback = useMemo(() => {
    if (!dbRef.current || !selectedStudentId || !selectedHomework) return null;
    return getHomeworkFeedback(
      dbRef.current,
      selectedStudentId,
      selectedHomework.id
    );
  }, [dbRef, selectedStudentId, selectedHomework]);

  // Get student grades
  const grades = useMemo(() => {
    if (!dbRef.current || !selectedStudentId || !selectedHomework) return [];
    return getStudentGrades(
      dbRef.current,
      selectedStudentId,
      selectedHomework.id
    );
  }, [dbRef, selectedStudentId, selectedHomework]);

  // Get question details from homework
  const questions = useMemo(() => {
    if (!dbRef.current || !selectedHomework) return [];
    return getQuestionsByHomework(dbRef.current, selectedHomework.id);
  }, [dbRef, selectedHomework]);

  // Create items for select input
  const items: QuestionItem[] = useMemo(() => {
    return grades.map((g) => {
      const question = questions.find((q) => q.index === g.question.index);
      const title = question?.title ?? `Question ${g.question.index + 1}`;
      const truncatedTitle =
        title.length > 30 ? `${title.slice(0, 27)}...` : title;
      return {
        label: `Q${g.question.index + 1}: ${truncatedTitle} (${
          g.gradedQuestion.score
        }/${g.question.possibleScore})`,
        value: g.question.index,
      };
    });
  }, [grades, questions]);

  const handleSelect = (item: QuestionItem) => {
    const grade = grades.find((g) => g.question.index === item.value);
    if (grade) {
      setSelectedQuestionIndex(item.value);
      setOriginalScore(grade.gradedQuestion.score);
      setMaxScore(grade.question.possibleScore);
      setState("question_detail");
    }
  };

  if (!student || !selectedHomework) {
    return <Text color="red">Student or homework not found</Text>;
  }

  const totalScore = grades.reduce((sum, g) => sum + g.gradedQuestion.score, 0);
  const totalPossible = grades.reduce(
    (sum, g) => sum + g.question.possibleScore,
    0
  );

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        Student: {student.name} ({student.studentId})
      </Text>
      <Text dimColor>
        Total Score: {totalScore}/{totalPossible}
      </Text>

      {/* Homework Feedback Section */}
      {feedback && feedback.feedback && (
        <Box
          marginTop={1}
          flexDirection="column"
          borderStyle="single"
          borderColor="gray"
        >
          <Text bold>Homework Feedback:</Text>
          <Text>{feedback.feedback}</Text>
        </Box>
      )}

      {/* Questions Section */}
      <Box marginTop={1} flexDirection="column">
        <Text bold>Questions:</Text>
        {items.length === 0 ? (
          <Text color="yellow">No graded questions found</Text>
        ) : (
          <Box marginTop={1}>
            <SelectInput items={items} onSelect={handleSelect} />
          </Box>
        )}
      </Box>

      <Box marginTop={1}>
        <ViewFooter hint="Enter to view question" />
      </Box>
    </Box>
  );
}
