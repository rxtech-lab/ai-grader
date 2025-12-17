import type { LanguageModel } from "ai";
import { Box, Text } from "ink";
import type { Homework, Student, Usage } from "../../schema";
import { AutoModeStatus } from "./auto-mode-status";
import { GradingHeader } from "./grading-header";

interface ConfirmToNextViewProps {
  currentIndex: number;
  totalStudents: number;
  student: Student;
  homework: Homework;
  maxScore: number;
  scrollViewHeight: number;
  model?: LanguageModel;
  usage?: Usage | null;
  isAutoMode: boolean;
  countdown?: number;
}

export function ConfirmToNextView({
  currentIndex,
  totalStudents,
  student,
  homework,
  maxScore,
  model,
  usage,
  isAutoMode,
  countdown,
}: ConfirmToNextViewProps) {
  const finalScore = student.gradePerQuestion.reduce(
    (sum, g) => sum + g.score,
    0
  );

  const feedbackContent = homework.questions
    .map((q, i) => {
      const grade = student.gradePerQuestion.find((g) => g.index === i);
      const lines = [`Q${i + 1}: ${grade?.score || 0}/${q.totalPoints}`];
      if (grade?.feedback) {
        lines.push(`  ${grade.feedback}`);
      }
      return lines.join("\n");
    })
    .join("\n\n");

  return (
    <Box flexDirection="column" padding={1}>
      <GradingHeader
        currentIndex={currentIndex}
        totalStudents={totalStudents}
        studentName={student.name}
        studentId={student.studentId}
        currentScore={finalScore}
        maxScore={maxScore}
        model={model}
      />
      <Box marginTop={1} flexDirection="column">
        <Text bold color="green">
          Completed: {student.name}
        </Text>
        <Box
          marginTop={1}
          borderStyle="single"
          borderColor="green"
          flexDirection="column"
        >
          <Box flexDirection="column">
            <Text bold>Feedback:</Text>
            <Text>{feedbackContent}</Text>
          </Box>
        </Box>
        <Box marginTop={1}>
          <Text bold>
            Total: {student.totalGrade.toFixed(1)}/{homework.totalPoints}
          </Text>
        </Box>
        {usage && (
          <Box marginTop={1} flexDirection="column">
            <Text dimColor>
              Usage: {usage.inputTokens.toLocaleString()} input /{" "}
              {usage.outputTokens.toLocaleString()} output tokens
            </Text>
            <Text dimColor>Cost: ${usage.totalCostUsd.toFixed(4)} USD</Text>
          </Box>
        )}
        <Box marginTop={1}>
          <Text color="cyan">[Y]</Text>
          <Text> Next student </Text>
          <Text color="yellow">[Q]</Text>
          <Text> Quit</Text>
        </Box>
        <AutoModeStatus isAutoMode={isAutoMode} countdown={countdown} />
      </Box>
    </Box>
  );
}
