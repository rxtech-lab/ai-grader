import React from "react";
import { Box, Text } from "ink";
import { Spinner } from "@inkjs/ui";
import type { GradeQuestion, Question } from "../schema";

interface QuestionItemProps {
  index: number;
  question: Question;
  grade?: GradeQuestion;
  isCurrentlyGrading: boolean;
  isSelected: boolean;
  isManualMode: boolean;
}

function QuestionItem({
  index,
  question,
  grade,
  isCurrentlyGrading,
  isSelected,
  isManualMode,
}: QuestionItemProps) {
  const getStatusIcon = () => {
    if (grade) return <Text color="green">✓</Text>;
    if (isCurrentlyGrading) return <Spinner type="dots" />;
    return <Text color="gray">○</Text>;
  };

  const getScoreText = () => {
    if (grade) {
      return (
        <Text>
          {isManualMode && isSelected ? "[" : ""}
          <Text color={grade.score === question.totalPoints ? "green" : "yellow"}>
            {grade.score}
          </Text>
          {isManualMode && isSelected ? "]" : ""}/{question.totalPoints} pts
        </Text>
      );
    }
    if (isCurrentlyGrading) {
      return <Text color="cyan">Evaluating...</Text>;
    }
    return <Text color="gray">Pending</Text>;
  };

  const getFeedbackSnippet = () => {
    if (!grade?.feedback) return null;
    const maxLength = 40;
    const snippet =
      grade.feedback.length > maxLength
        ? grade.feedback.slice(0, maxLength) + "..."
        : grade.feedback;
    return (
      <Text color="gray" dimColor>
        {" - "}
        {snippet}
      </Text>
    );
  };

  return (
    <Box>
      {isManualMode && isSelected && <Text color="cyan">{"> "}</Text>}
      {isManualMode && !isSelected && <Text>{"  "}</Text>}
      {getStatusIcon()}
      <Text> Q{index + 1}: </Text>
      {getScoreText()}
      {getFeedbackSnippet()}
    </Box>
  );
}

interface QuestionListProps {
  questions: Question[];
  grades: GradeQuestion[];
  currentlyGradingIndex?: number;
  selectedIndex?: number;
  isManualMode: boolean;
}

export function QuestionList({
  questions,
  grades,
  currentlyGradingIndex,
  selectedIndex = 0,
  isManualMode,
}: QuestionListProps) {
  const totalScore = grades.reduce((sum, g) => sum + g.score, 0);
  const maxTotalScore = questions.reduce((sum, q) => sum + q.totalPoints, 0);

  return (
    <Box flexDirection="column" marginY={1}>
      <Text bold color="white">
        {isManualMode ? "Grade Review" : "Grading Progress"}:
      </Text>
      <Box flexDirection="column" marginTop={1}>
        {questions.map((question, index) => {
          const grade = grades.find((g) => g.index === index);
          return (
            <QuestionItem
              key={index}
              index={index}
              question={question}
              grade={grade}
              isCurrentlyGrading={currentlyGradingIndex === index}
              isSelected={isManualMode && selectedIndex === index}
              isManualMode={isManualMode}
            />
          );
        })}
      </Box>
      <Box marginTop={1} borderStyle="single" borderTop borderBottom={false} borderLeft={false} borderRight={false}>
        <Text bold>
          TOTAL: {totalScore}/{maxTotalScore}{" "}
          {maxTotalScore > 0 && (
            <Text color="cyan">({((totalScore / maxTotalScore) * 100).toFixed(1)}%)</Text>
          )}
        </Text>
      </Box>
    </Box>
  );
}
