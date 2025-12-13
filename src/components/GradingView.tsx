import React, { useState, useEffect } from "react";
import { Box, Text, useInput } from "ink";
import { ProgressBar } from "@inkjs/ui";
import { StudentCard } from "./StudentCard";
import { QuestionList } from "./QuestionList";
import { FeedbackBox } from "./FeedbackBox";
import { GradeEditor } from "./GradeEditor";
import type { Student, Question, GradeQuestion, GradingEvent } from "../schema";

interface GradingViewProps {
  mode: "auto" | "manual";
  currentStudent: Student;
  currentFilePath: string;
  questions: Question[];
  grades: GradeQuestion[];
  currentlyGradingIndex?: number;
  latestFeedback?: { questionIndex: number; feedback: string };
  progress: { current: number; total: number };
  onModeToggle: () => void;
  onOpenPdf: () => void;
  onUpdateGrade: (questionIndex: number, newScore: number) => void;
  onNextStudent: () => void;
  onSkipStudent: () => void;
  onQuit: () => void;
}

export function GradingView({
  mode,
  currentStudent,
  currentFilePath,
  questions,
  grades,
  currentlyGradingIndex,
  latestFeedback,
  progress,
  onModeToggle,
  onOpenPdf,
  onUpdateGrade,
  onNextStudent,
  onSkipStudent,
  onQuit,
}: GradingViewProps) {
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [isEditing, setIsEditing] = useState(false);

  const isGradingComplete = grades.length === questions.length;
  const isManualMode = mode === "manual";

  useInput((input, key) => {
    if (isEditing) return;

    // Mode toggle
    if (key.tab && key.shift) {
      onModeToggle();
      return;
    }

    // Open PDF
    if (input.toLowerCase() === "o") {
      onOpenPdf();
      return;
    }

    // Quit
    if (input.toLowerCase() === "q") {
      onQuit();
      return;
    }

    if (isManualMode && isGradingComplete) {
      // Navigation in manual mode
      if (key.upArrow) {
        setSelectedIndex((prev) => Math.max(0, prev - 1));
      } else if (key.downArrow) {
        setSelectedIndex((prev) => Math.min(questions.length - 1, prev + 1));
      } else if (key.return) {
        setIsEditing(true);
      } else if (input.toLowerCase() === "n") {
        onNextStudent();
      } else if (input.toLowerCase() === "s") {
        onSkipStudent();
      }
    }
  });

  const handleSaveGrade = (newScore: number) => {
    onUpdateGrade(selectedIndex, newScore);
    setIsEditing(false);
  };

  const handleCancelEdit = () => {
    setIsEditing(false);
  };

  const progressPercent = (progress.current / progress.total) * 100;
  const runningTotal = grades.reduce((sum, g) => sum + g.score, 0);
  const maxPossibleSoFar = grades.reduce((sum, g) => {
    const q = questions.find((_, i) => i === g.index);
    return sum + (q?.totalPoints || 0);
  }, 0);

  if (isEditing && isGradingComplete) {
    const selectedGrade = grades.find((g) => g.index === selectedIndex);
    if (selectedGrade) {
      return (
        <GradeEditor
          questionIndex={selectedIndex}
          question={questions[selectedIndex]!}
          currentGrade={selectedGrade}
          onSave={handleSaveGrade}
          onCancel={handleCancelEdit}
          onOpenPdf={onOpenPdf}
        />
      );
    }
  }

  return (
    <Box flexDirection="column" paddingX={2} paddingY={1}>
      <Text bold color="cyan">
        HOMEWORK GRADER - {isGradingComplete ? "Review" : "Grading in Progress"} [
        <Text color={isManualMode ? "yellow" : "green"}>
          {isManualMode ? "MANUAL" : "AUTO"}
        </Text>
        ]
      </Text>

      <Box marginTop={1}>
        <Text>Progress: </Text>
        <Box width={40}>
          <ProgressBar value={progressPercent} />
        </Box>
        <Text>
          {" "}
          {progress.current}/{progress.total} ({progressPercent.toFixed(0)}%)
        </Text>
      </Box>

      <StudentCard student={currentStudent} filePath={currentFilePath} />

      <QuestionList
        questions={questions}
        grades={grades}
        currentlyGradingIndex={currentlyGradingIndex}
        selectedIndex={selectedIndex}
        isManualMode={isManualMode && isGradingComplete}
      />

      {maxPossibleSoFar > 0 && (
        <Box marginTop={1}>
          <Text>
            Running Total: {runningTotal}/{maxPossibleSoFar} pts
          </Text>
        </Box>
      )}

      {latestFeedback && (
        <FeedbackBox
          questionIndex={latestFeedback.questionIndex}
          feedback={latestFeedback.feedback}
        />
      )}

      <Box marginTop={2}>
        {isManualMode && isGradingComplete ? (
          <Text color="gray">
            [↑↓] Select  [Enter] Edit Score  [N] Next  [S] Skip  [O] Open PDF  [Shift+Tab] Switch to Auto  [Q] Quit & Save
          </Text>
        ) : (
          <Text color="gray">
            [Shift+Tab] Switch to {isManualMode ? "Auto" : "Manual"}  [O] Open PDF  [Ctrl+C] Pause  [Q] Quit & Save
          </Text>
        )}
      </Box>
    </Box>
  );
}
