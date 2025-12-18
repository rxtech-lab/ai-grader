import type { LanguageModel } from "ai";
import { Box, Text } from "ink";
import type { GradeQuestion, Submission } from "../../schema";
import { AutoModeStatus } from "./auto-mode-status";
import { GradingHeader } from "./grading-header";

interface ConfirmGradeViewProps {
  currentIndex: number;
  totalStudents: number;
  submission: Submission;
  isAlreadyGraded: boolean;
  currentGrades: GradeQuestion[];
  maxScore: number;
  model?: LanguageModel;
  isAutoMode: boolean;
}

export function ConfirmGradeView({
  currentIndex,
  totalStudents,
  submission,
  isAlreadyGraded,
  currentGrades,
  maxScore,
  model,
  isAutoMode,
}: ConfirmGradeViewProps) {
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
      />
      <Box marginTop={1} flexDirection="column">
        {isAlreadyGraded ? (
          <Text color="yellow">
            This student has already been graded. Do you want to regrade?
          </Text>
        ) : (
          <Text>Ready to grade this student.</Text>
        )}
        <Box marginTop={1}>
          <Text color="cyan">[Y]</Text>
          <Text> {isAlreadyGraded ? "Regrade" : "Grade"} </Text>
          <Text color="yellow">[N]</Text>
          <Text> Skip to next student </Text>
          <Text color="red">[Q]</Text>
          <Text> Quit</Text>
        </Box>
        <AutoModeStatus isAutoMode={isAutoMode} />
      </Box>
    </Box>
  );
}
