import { Box, Text } from "ink";
import SelectInput from "ink-select-input";
import { useState, useEffect, useMemo } from "react";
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

type Student = Awaited<ReturnType<typeof getStudent>>;
type Feedback = Awaited<ReturnType<typeof getHomeworkFeedback>>;
type Grades = Awaited<ReturnType<typeof getStudentGrades>>;
type Questions = Awaited<ReturnType<typeof getQuestionsByHomework>>;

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

  const [student, setStudent] = useState<Student>(undefined);
  const [feedback, setFeedback] = useState<Feedback>(undefined);
  const [grades, setGrades] = useState<Grades>([]);
  const [questions, setQuestions] = useState<Questions>([]);

  // Load student info
  useEffect(() => {
    const load = async () => {
      if (!dbRef.current || !selectedStudentId) {
        setStudent(undefined);
        return;
      }
      const result = await getStudent(dbRef.current, selectedStudentId);
      setStudent(result);
    };
    load();
  }, [dbRef, selectedStudentId]);

  // Load homework feedback
  useEffect(() => {
    const load = async () => {
      if (!dbRef.current || !selectedStudentId || !selectedHomework) {
        setFeedback(undefined);
        return;
      }
      const result = await getHomeworkFeedback(
        dbRef.current,
        selectedStudentId,
        selectedHomework.id
      );
      setFeedback(result);
    };
    load();
  }, [dbRef, selectedStudentId, selectedHomework]);

  // Load student grades
  useEffect(() => {
    const load = async () => {
      if (!dbRef.current || !selectedStudentId || !selectedHomework) {
        setGrades([]);
        return;
      }
      const result = await getStudentGrades(
        dbRef.current,
        selectedStudentId,
        selectedHomework.id
      );
      setGrades(result);
    };
    load();
  }, [dbRef, selectedStudentId, selectedHomework]);

  // Load question details from homework
  useEffect(() => {
    const load = async () => {
      if (!dbRef.current || !selectedHomework) {
        setQuestions([]);
        return;
      }
      const result = await getQuestionsByHomework(dbRef.current, selectedHomework.id);
      setQuestions(result);
    };
    load();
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
  const weightedScore = totalPossible > 0
    ? Math.round((totalScore / totalPossible) * (selectedHomework?.totalPoints ?? 0) * 10) / 10
    : 0;

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        Student: {student.name} ({student.studentId})
      </Text>
      <Text dimColor>
        Total Score: {totalScore}/{totalPossible} (HW: {weightedScore}/{selectedHomework.totalPoints})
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
