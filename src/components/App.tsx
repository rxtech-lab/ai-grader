import React, { useState, useEffect, useCallback, useRef } from "react";
import { Box, Text, useApp } from "ink";
import { Spinner } from "@inkjs/ui";
import { SetupForm } from "./SetupForm";
import { ConfigForm } from "./ConfigForm";
import { ResumePrompt } from "./ResumePrompt";
import { GradingView } from "./GradingView";
import { ErrorView } from "./ErrorView";
import { Summary } from "./Summary";
import {
  loadProgress,
  saveProgress,
  clearProgress,
  isStudentGraded,
  markStudentAsGraded,
  createInitialProgress,
} from "../progress";
import { gradeSubmission, createGradingSandbox } from "../grader";
import { readSubmissions } from "../reader";
import { writeGradesToCsv, appendGradeToCsv } from "../writer";
import type {
  Homework,
  Student,
  GradeQuestion,
  GradingEvent,
  GradingProgress,
  Submission,
} from "../schema";
import type { LanguageModel } from "ai";
import type { Sandbox } from "@vercel/sandbox";

type AppState =
  | "setup"
  | "loading"
  | "resume_prompt"
  | "config"
  | "grading"
  | "error"
  | "summary";

interface AppProps {
  model: LanguageModel;
}

export function App({ model }: AppProps) {
  const { exit } = useApp();

  // App state
  const [state, setState] = useState<AppState>("setup");
  const [error, setError] = useState<Error | null>(null);

  // Setup data
  const [homeworkSpecPath, setHomeworkSpecPath] = useState("");
  const [folderPath, setFolderPath] = useState("");
  const [homework, setHomework] = useState<Homework | null>(null);
  const [submissions, setSubmissions] = useState<Submission[]>([]);
  const [progress, setProgress] = useState<GradingProgress | null>(null);

  // Config data
  const [outputCsv, setOutputCsv] = useState("");
  const [mode, setMode] = useState<"auto" | "manual">("auto");

  // Grading state
  const [currentIndex, setCurrentIndex] = useState(0);
  const [currentGrades, setCurrentGrades] = useState<GradeQuestion[]>([]);
  const [currentlyGradingIndex, setCurrentlyGradingIndex] = useState<number | undefined>();
  const [latestFeedback, setLatestFeedback] = useState<{ questionIndex: number; feedback: string } | undefined>();
  const [gradedStudents, setGradedStudents] = useState<Student[]>([]);

  // Sandbox
  const sandboxRef = useRef<Sandbox | null>(null);

  const currentSubmission = submissions[currentIndex];
  const totalStudents = submissions.length;

  // Load homework spec and submissions after setup
  const handleSetupSubmit = async (hwPath: string, folder: string) => {
    setHomeworkSpecPath(hwPath);
    setFolderPath(folder);
    setState("loading");

    try {
      // Load homework spec
      const hwFile = Bun.file(hwPath);
      const hwData = await hwFile.json();
      setHomework(hwData as Homework);

      // Load submissions
      const subs = await readSubmissions(folder);
      setSubmissions(subs);

      // Check for existing progress
      const existingProgress = await loadProgress(folder);
      if (existingProgress && existingProgress.gradedStudentIds.length > 0) {
        setProgress(existingProgress);
        setState("resume_prompt");
      } else {
        setState("config");
      }
    } catch (err) {
      setError(err instanceof Error ? err : new Error(String(err)));
      setState("error");
    }
  };

  // Handle resume selection
  const handleResume = async () => {
    if (!progress) return;

    setOutputCsv(progress.outputCsv);
    setMode(progress.mode);

    // Find first non-graded student
    const firstNonGraded = submissions.findIndex(
      (sub) => !isStudentGraded(progress, sub.student.studentId)
    );
    setCurrentIndex(firstNonGraded >= 0 ? firstNonGraded : 0);

    // Load already graded students for summary
    const graded = submissions
      .filter((sub) => isStudentGraded(progress, sub.student.studentId))
      .map((sub) => sub.student);
    setGradedStudents(graded);

    setState("grading");
    await startGrading();
  };

  // Handle starting fresh
  const handleStartFresh = async () => {
    await clearProgress(folderPath);
    setProgress(null);
    setState("config");
  };

  // Handle config submission
  const handleConfigSubmit = async (csv: string, selectedMode: "auto" | "manual") => {
    setOutputCsv(csv);
    setMode(selectedMode);

    // Create initial progress
    const newProgress = createInitialProgress(homeworkSpecPath, folderPath, csv, selectedMode);
    setProgress(newProgress);
    await saveProgress(newProgress);

    // Initialize CSV file with headers
    if (homework) {
      await writeGradesToCsv([], homework.questions, csv);
    }

    setState("grading");
    await startGrading();
  };

  // Start grading current student
  const startGrading = async () => {
    try {
      // Create sandbox if needed and not already created
      if (!sandboxRef.current) {
        sandboxRef.current = await createGradingSandbox();
      }
    } catch (err) {
      console.error("Failed to create sandbox:", err);
      // Continue without sandbox
    }

    gradeCurrentStudent();
  };

  // Grade the current student
  const gradeCurrentStudent = async () => {
    if (!currentSubmission || !homework) return;

    setCurrentGrades([]);
    setCurrentlyGradingIndex(undefined);
    setLatestFeedback(undefined);

    try {
      const generator = gradeSubmission(
        currentSubmission,
        homework,
        model,
        sandboxRef.current
      );

      for await (const event of generator) {
        handleGradingEvent(event);
      }
    } catch (err) {
      setError(err instanceof Error ? err : new Error(String(err)));
      setState("error");
    }
  };

  // Handle grading events
  const handleGradingEvent = (event: GradingEvent) => {
    switch (event.type) {
      case "start":
        // Grading started
        break;
      case "question_start":
        if (event.questionIndex !== undefined) {
          setCurrentlyGradingIndex(event.questionIndex);
        }
        break;
      case "question_done":
        if (event.questionIndex !== undefined && event.score !== undefined) {
          setCurrentGrades((prev) => [
            ...prev.filter((g) => g.index !== event.questionIndex),
            {
              index: event.questionIndex!,
              score: event.score!,
              feedback: event.feedback || "",
            },
          ]);
          setCurrentlyGradingIndex(undefined);
          if (event.feedback) {
            setLatestFeedback({
              questionIndex: event.questionIndex,
              feedback: event.feedback,
            });
          }
        }
        break;
      case "complete":
        if (event.student) {
          handleStudentComplete(event.student);
        }
        break;
      case "error":
        if (event.error) {
          setError(event.error);
          setState("error");
        }
        break;
    }
  };

  // Handle student completion
  const handleStudentComplete = async (student: Student) => {
    // Save grade to CSV
    if (homework) {
      await appendGradeToCsv(student, homework.questions, outputCsv);
    }

    // Update progress
    if (progress) {
      const updatedProgress = await markStudentAsGraded(progress, student.studentId);
      setProgress(updatedProgress);
    }

    // Add to graded students
    setGradedStudents((prev) => [...prev, student]);

    // In auto mode, move to next student automatically
    if (mode === "auto") {
      moveToNextStudent();
    }
  };

  // Move to next student
  const moveToNextStudent = () => {
    const nextIndex = currentIndex + 1;
    if (nextIndex >= totalStudents) {
      // All done
      setState("summary");
      // Cleanup sandbox
      if (sandboxRef.current) {
        sandboxRef.current.stop();
        sandboxRef.current = null;
      }
    } else {
      setCurrentIndex(nextIndex);
      gradeCurrentStudent();
    }
  };

  // Skip current student
  const handleSkipStudent = () => {
    moveToNextStudent();
  };

  // Toggle mode
  const handleModeToggle = () => {
    setMode((prev) => (prev === "auto" ? "manual" : "auto"));
  };

  // Open PDF
  const handleOpenPdf = () => {
    if (currentSubmission) {
      Bun.$`open ${currentSubmission.filePath}`.quiet();
    }
  };

  // Update grade (manual mode)
  const handleUpdateGrade = (questionIndex: number, newScore: number) => {
    setCurrentGrades((prev) =>
      prev.map((g) =>
        g.index === questionIndex ? { ...g, score: newScore } : g
      )
    );
  };

  // Handle next student in manual mode
  const handleNextStudent = () => {
    if (!currentSubmission || !homework) return;

    // Create student with updated grades
    const totalGrade = currentGrades.reduce((sum, g) => sum + g.score, 0);
    const student: Student = {
      ...currentSubmission.student,
      gradePerQuestion: currentGrades,
      totalGrade,
    };

    handleStudentComplete(student);
  };

  // Handle quit
  const handleQuit = () => {
    // Cleanup sandbox
    if (sandboxRef.current) {
      sandboxRef.current.stop();
      sandboxRef.current = null;
    }
    exit();
  };

  // Retry grading
  const handleRetry = () => {
    setError(null);
    setState("grading");
    gradeCurrentStudent();
  };

  // Calculate max total score
  const maxTotalScore = homework?.questions.reduce((sum, q) => sum + q.totalPoints, 0) || 0;

  // Render based on state
  switch (state) {
    case "setup":
      return <SetupForm onSubmit={handleSetupSubmit} />;

    case "loading":
      return (
        <Box flexDirection="column" paddingX={2} paddingY={1}>
          <Text bold color="cyan">HOMEWORK GRADER</Text>
          <Box marginTop={2}>
            <Spinner type="dots" />
            <Text> Loading...</Text>
          </Box>
        </Box>
      );

    case "resume_prompt":
      return progress ? (
        <ResumePrompt
          progress={progress}
          totalStudents={totalStudents}
          onResume={handleResume}
          onStartFresh={handleStartFresh}
        />
      ) : null;

    case "config":
      return (
        <ConfigForm
          pdfCount={totalStudents}
          onSubmit={handleConfigSubmit}
          onBack={() => setState("setup")}
        />
      );

    case "grading":
      return currentSubmission && homework ? (
        <GradingView
          mode={mode}
          currentStudent={currentSubmission.student}
          currentFilePath={currentSubmission.filePath}
          questions={homework.questions}
          grades={currentGrades}
          currentlyGradingIndex={currentlyGradingIndex}
          latestFeedback={latestFeedback}
          progress={{ current: currentIndex + 1, total: totalStudents }}
          onModeToggle={handleModeToggle}
          onOpenPdf={handleOpenPdf}
          onUpdateGrade={handleUpdateGrade}
          onNextStudent={handleNextStudent}
          onSkipStudent={handleSkipStudent}
          onQuit={handleQuit}
        />
      ) : null;

    case "error":
      return error && currentSubmission ? (
        <ErrorView
          studentName={currentSubmission.student.name}
          studentId={currentSubmission.student.studentId}
          error={error}
          onRetry={handleRetry}
          onSkip={handleSkipStudent}
          onQuit={handleQuit}
        />
      ) : null;

    case "summary":
      return (
        <Summary
          students={gradedStudents}
          outputCsv={outputCsv}
          maxTotalScore={maxTotalScore}
          onExit={handleQuit}
        />
      );

    default:
      return null;
  }
}
