import React from "react";
import { Box, Text, useInput } from "ink";

interface ErrorViewProps {
  studentName: string;
  studentId: string;
  error: Error;
  onRetry: () => void;
  onSkip: () => void;
  onQuit: () => void;
}

export function ErrorView({
  studentName,
  studentId,
  error,
  onRetry,
  onSkip,
  onQuit,
}: ErrorViewProps) {
  useInput((input, key) => {
    if (input.toLowerCase() === "r") {
      onRetry();
    } else if (input.toLowerCase() === "s") {
      onSkip();
    } else if (input.toLowerCase() === "q") {
      onQuit();
    }
  });

  return (
    <Box flexDirection="column" paddingX={2} paddingY={1}>
      <Text bold color="red">
        HOMEWORK GRADER - Error
      </Text>

      <Box marginTop={2}>
        <Text color="yellow">
          Failed to grade student: {studentName} ({studentId})
        </Text>
      </Box>

      <Box marginTop={1} flexDirection="column">
        <Text bold>Error:</Text>
        <Text color="red">{error.message}</Text>
      </Box>

      <Box marginTop={2}>
        <Text color="gray">
          [R] Retry  [S] Skip  [Q] Quit & Save
        </Text>
      </Box>
    </Box>
  );
}
