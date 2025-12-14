import { Spinner } from "@inkjs/ui";
import type { LanguageModel } from "ai";
import { Box, Text } from "ink";

interface GradingHeaderProps {
  currentIndex: number;
  totalStudents: number;
  studentName: string;
  studentId: string;
  currentScore: number;
  maxScore: number;
  model?: LanguageModel;
  isGrading?: boolean;
}

export function GradingHeader({
  currentIndex,
  totalStudents,
  studentName,
  studentId,
  currentScore,
  maxScore,
  model,
  isGrading = false,
}: GradingHeaderProps) {
  return (
    <Box flexDirection="column">
      <Box
        flexDirection="row"
        alignItems="flex-start"
        justifyContent="flex-start"
        gap={1}
      >
        {isGrading && <Spinner type="dots" />}
        <Text bold color="cyan">
          Grading Progress: {currentIndex + 1}/{totalStudents}
        </Text>
        {!model && (
          <Text bold color="yellow">
            (Using Claude Code)
          </Text>
        )}
      </Box>
      <Text bold>
        Student: {studentName} ({studentId}) | Current score: {currentScore}/
        {maxScore}
      </Text>
    </Box>
  );
}
