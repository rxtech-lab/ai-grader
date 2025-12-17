import type { LanguageModel } from "ai";
import { Box, Text } from "ink";
import type { GradeQuestion, GradingMessage, Submission } from "../../schema";
import { AutoModeStatus } from "./auto-mode-status";
import { GradingHeader } from "./grading-header";
import { MessageList } from "./message-list";

interface GradingViewProps {
  currentIndex: number;
  totalStudents: number;
  submission: Submission;
  currentGrades: GradeQuestion[];
  maxScore: number;
  messages: GradingMessage[];
  scrollViewHeight: number;
  model?: LanguageModel;
  error: string | null;
  isAutoMode: boolean;
}

export function GradingView({
  currentIndex,
  totalStudents,
  submission,
  currentGrades,
  maxScore,
  messages,
  scrollViewHeight,
  model,
  error,
  isAutoMode,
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
        {messages.length > 0 && (
          <MessageList
            messages={messages}
            height={scrollViewHeight}
            autoScroll
          />
        )}
        {currentGrades.length > 0 && messages.length === 0 && (
          <Box marginTop={1} flexDirection="column">
            <Text bold>Feedback</Text>
            <Text dimColor wrap="wrap">
              {currentGrades[currentGrades.length - 1]?.feedback ??
                "No feedback yet"}
            </Text>
          </Box>
        )}
        <AutoModeStatus isAutoMode={isAutoMode} />
      </Box>
    </Box>
  );
}
