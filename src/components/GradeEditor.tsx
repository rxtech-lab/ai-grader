import React, { useState, useRef } from "react";
import { Box, Text, useInput } from "ink";
import { TextInput } from "@inkjs/ui";
import type { GradeQuestion, Question } from "../schema";

interface GradeEditorProps {
  questionIndex: number;
  question: Question;
  currentGrade: GradeQuestion;
  onSave: (newScore: number) => void;
  onCancel: () => void;
  onOpenPdf: () => void;
}

export function GradeEditor({
  questionIndex,
  question,
  currentGrade,
  onSave,
  onCancel,
  onOpenPdf,
}: GradeEditorProps) {
  const [error, setError] = useState<string | null>(null);
  const scoreRef = useRef(currentGrade.score.toString());

  useInput((input, key) => {
    if (key.escape) {
      onCancel();
    }
    if (input.toLowerCase() === "o") {
      onOpenPdf();
    }
  });

  const handleChange = (value: string) => {
    scoreRef.current = value;
  };

  const handleSubmit = (value: string) => {
    const newScore = parseInt(value, 10);
    if (isNaN(newScore)) {
      setError("Please enter a valid number");
      return;
    }
    if (newScore < 0) {
      setError("Score cannot be negative");
      return;
    }
    if (newScore > question.totalPoints) {
      setError(`Score cannot exceed ${question.totalPoints}`);
      return;
    }
    onSave(newScore);
  };

  return (
    <Box
      flexDirection="column"
      borderStyle="double"
      borderColor="cyan"
      paddingX={2}
      paddingY={1}
    >
      <Text bold color="cyan">
        Edit Grade for Q{questionIndex + 1}
      </Text>

      <Box marginTop={1}>
        <Text>Current Score: {currentGrade.score}/{question.totalPoints}</Text>
      </Box>

      <Box marginTop={1}>
        <Text>New Score: </Text>
        <TextInput
          defaultValue={currentGrade.score.toString()}
          onChange={handleChange}
          onSubmit={handleSubmit}
          placeholder={`0-${question.totalPoints}`}
        />
      </Box>

      {error && (
        <Box marginTop={1}>
          <Text color="red">{error}</Text>
        </Box>
      )}

      <Box marginTop={1}>
        <Text dimColor>Feedback: {currentGrade.feedback}</Text>
      </Box>

      <Box marginTop={1}>
        <Text color="gray">
          [Enter] Save  [Esc] Cancel  [O] Open PDF
        </Text>
      </Box>
    </Box>
  );
}
