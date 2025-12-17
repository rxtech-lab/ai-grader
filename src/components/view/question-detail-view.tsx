import { Box, Text, useInput } from "ink";
import TextInput from "ink-text-input";
import { useMemo, useState, useEffect } from "react";
import { getQuestionsByHomework } from "../../db/queries";
import { useAppContext } from "../../hooks/use-app-context";
import {
  useStudentGrades,
  useUpdateGrade,
} from "../../hooks/use-student-grades";
import { useViewContext } from "../../hooks/use-view-context";
import { ViewFooter } from "./view-footer";

type Questions = Awaited<ReturnType<typeof getQuestionsByHomework>>;

export function QuestionDetailView() {
  const { dbRef } = useAppContext();
  const {
    state,
    setState,
    selectedHomework,
    selectedStudentId,
    selectedQuestionIndex,
    editScore,
    setEditScore,
    originalScore,
    maxScore,
  } = useViewContext();

  const [validationError, setValidationError] = useState<string | null>(null);
  const [questions, setQuestions] = useState<Questions>([]);

  // Get student grades using TanStack Query
  const { data: grades = [] } = useStudentGrades(
    selectedStudentId,
    selectedHomework?.id ?? null
  );

  // Mutation for updating grade
  const updateGradeMutation = useUpdateGrade();

  // Load question details (async)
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

  // Get current question and grade
  const currentGrade = useMemo(() => {
    return grades.find((g) => g.question.index === selectedQuestionIndex);
  }, [grades, selectedQuestionIndex]);

  const currentQuestion = useMemo(() => {
    return questions.find((q) => q.index === selectedQuestionIndex);
  }, [questions, selectedQuestionIndex]);

  // Validate score
  const validateScore = (value: string): { valid: boolean; error?: string } => {
    const num = parseFloat(value);
    if (isNaN(num)) {
      return { valid: false, error: "Score must be a number" };
    }
    if (num < 0) {
      return { valid: false, error: "Score cannot be negative" };
    }
    if (num > maxScore) {
      return { valid: false, error: `Score cannot exceed ${maxScore}` };
    }
    return { valid: true };
  };

  // Handle edit score input
  const handleScoreChange = (value: string) => {
    setEditScore(value);
    setValidationError(null);
  };

  // Handle edit score submit
  const handleScoreSubmit = () => {
    const validation = validateScore(editScore);
    if (!validation.valid) {
      setValidationError(validation.error ?? "Invalid score");
      return;
    }
    setState("confirm_edit");
  };

  // Handle confirm edit
  const handleConfirm = () => {
    if (
      !dbRef.current ||
      !selectedStudentId ||
      !selectedHomework ||
      selectedQuestionIndex === null
    ) {
      return;
    }

    const newScore = parseFloat(editScore);
    const feedback = currentGrade?.gradedQuestion.feedback ?? "";

    updateGradeMutation.mutate({
      studentId: selectedStudentId,
      questionIndex: selectedQuestionIndex,
      homeworkId: selectedHomework.id,
      score: newScore,
      feedback,
    });

    // Go back to question detail with updated score
    setState("question_detail");
    setEditScore("");
  };

  // Handle keyboard input for question_detail state
  useInput(
    (input) => {
      if (state === "question_detail" && input.toLowerCase() === "e") {
        setEditScore(String(currentGrade?.gradedQuestion.score ?? 0));
        setState("edit_score");
      }
    },
    { isActive: state === "question_detail" }
  );

  // Handle keyboard input for confirm_edit state
  useInput(
    (input) => {
      if (state === "confirm_edit") {
        if (input.toLowerCase() === "y") {
          handleConfirm();
        } else if (input.toLowerCase() === "n") {
          setState("edit_score");
        }
      }
    },
    { isActive: state === "confirm_edit" }
  );

  if (!currentGrade || !currentQuestion || !selectedHomework) {
    return <Text color="red">Question not found</Text>;
  }

  const questionTitle = currentQuestion.title;
  const score = currentGrade.gradedQuestion.score;
  const feedback =
    currentGrade.gradedQuestion.feedback ?? "No feedback available";

  // Render based on state
  if (state === "confirm_edit") {
    return (
      <Box flexDirection="column" padding={1}>
        <Text bold color="yellow">
          Confirm Score Change
        </Text>
        <Box marginTop={1}>
          <Text>
            Change Q{selectedQuestionIndex! + 1} score from{" "}
            <Text color="cyan">{originalScore}</Text> to{" "}
            <Text color="green">{editScore}</Text>?
          </Text>
        </Box>
        <Box marginTop={1}>
          <Text>
            <Text color="cyan">[Y]</Text> Yes {"  "}
            <Text color="yellow">[N]</Text> No
          </Text>
        </Box>
      </Box>
    );
  }

  if (state === "edit_score") {
    return (
      <Box flexDirection="column" padding={1}>
        <Text bold color="cyan">
          Edit Score: Q{selectedQuestionIndex! + 1}
        </Text>
        <Text dimColor>Question: {questionTitle}</Text>
        <Text dimColor>
          Current Score: {originalScore}/{maxScore}
        </Text>

        <Box marginTop={1} flexDirection="column">
          <Box>
            <Text>New Score: </Text>
            <TextInput
              value={editScore}
              onChange={handleScoreChange}
              onSubmit={handleScoreSubmit}
              placeholder={`0-${maxScore}`}
            />
          </Box>
          {validationError && <Text color="red">{validationError}</Text>}
        </Box>

        <Box marginTop={1}>
          <ViewFooter hint="Enter to confirm" />
        </Box>
      </Box>
    );
  }

  // Default: question_detail state
  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        Q{selectedQuestionIndex! + 1}: {questionTitle}
      </Text>
      <Text>
        Score: <Text color="green">{score}</Text>/{maxScore}
      </Text>

      <Box marginTop={1} flexDirection="column">
        <Text bold>Feedback:</Text>
        <Text>{feedback}</Text>
      </Box>

      <Box marginTop={1}>
        <ViewFooter hint="E to edit score" />
      </Box>
    </Box>
  );
}
