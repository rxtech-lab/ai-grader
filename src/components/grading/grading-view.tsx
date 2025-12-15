import type { LanguageModel } from "ai";
import { Box, Text } from "ink";
import type { GradeQuestion, Submission } from "../../schema";
import { GradingHeader } from "./grading-header";
import { ScrollableBox } from "../scrollable-box";

interface GradingViewProps {
  currentIndex: number;
  totalStudents: number;
  submission: Submission;
  currentGrades: GradeQuestion[];
  maxScore: number;
  assistantMessage: string;
  scrollViewHeight: number;
  model?: LanguageModel;
  error: string | null;
}

export function GradingView({
  currentIndex,
  totalStudents,
  submission,
  currentGrades,
  maxScore,
  assistantMessage,
  scrollViewHeight,
  model,
  error,
}: GradingViewProps) {
  const currentScore = currentGrades.reduce((sum, g) => sum + g.score, 0);

  return (
    <Box flexDirection="column" padding={1}>
      <GradingHeader
        currentIndex={currentIndex}
        totalStudents={totalStudents}
        studentName={submission.student.name}
        studentId={submission.student.studentId}
        currentScore={currentScore}
        maxScore={maxScore}
        model={model}
        isGrading={!error}
      />
      {error && (
        <Box marginTop={1} flexDirection="column">
          <Text color="red">{error}</Text>
        </Box>
      )}
      <Box marginTop={1} flexDirection="column">
        {assistantMessage.length > 0 && (
          <ScrollableBox
            content={assistantMessage}
            height={scrollViewHeight}
            title="Assistant Message"
            autoScroll
          />
        )}
        {currentGrades.length > 0 && !assistantMessage && (
          <Box marginTop={1} flexDirection="column">
            <Text bold>Feedback</Text>
            <Text dimColor wrap="wrap">
              {currentGrades[currentGrades.length - 1]?.feedback ??
                "No feedback yet"}
            </Text>
          </Box>
        )}
      </Box>
    </Box>
  );
}
