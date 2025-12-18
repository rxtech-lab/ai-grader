import type { LanguageModel } from "ai";
import { useInput } from "ink";
import { useEffect, useState, useRef } from "react";
import { CompletedView } from "../components/grading/completed-view";
import { ConfirmGradeView } from "../components/grading/confirm-grade-view";
import { ConfirmToNextView } from "../components/grading/confirm-to-next-view";
import { FolderInputView } from "../components/grading/folder-input-view";
import { GradingView } from "../components/grading/grading-view";
import { LoadingView } from "../components/grading/loading-view";
import { SpecInputView } from "../components/grading/spec-input-view";
import { DB_PATH } from "../db";
import { countGradedQuestions } from "../db/queries";
import { useAppContext } from "../hooks/use-app-context";
import { useGradingContext } from "../hooks/use-grading-context";
import { readHomeworkSpec, readSubmissions } from "../reader";

const SCROLL_VIEW_HEIGHT = 20;

export interface GradingContentProps {
  model?: LanguageModel;
}

export function GradingContent({ model }: GradingContentProps) {
  const { initializeApp, cleanupApp, dbRef, setCurrentMode } = useAppContext();
  const {
    state,
    setState,
    setSpecPath,
    homework,
    setHomework,
    setSubmissions,
    currentIndex,
    setCurrentIndex,
    currentGrades,
    completedStudent,
    currentUsage,
    error,
    setError,
    messages,
    setMessages,
    currentSubmission,
    totalStudents,
    maxScore,
    gradeCurrentStudent,
    isAutoMode,
    setIsAutoMode,
  } = useGradingContext();

  // Countdown timer for auto mode transition
  const [countdown, setCountdown] = useState(0);
  const autoModeTriggeredRef = useRef(false);
  const [isAlreadyGraded, setIsAlreadyGraded] = useState(false);

  // Reset auto mode trigger when student changes
  useEffect(() => {
    autoModeTriggeredRef.current = false;
  }, [currentIndex]);

  // Check if current student is already graded
  useEffect(() => {
    const checkGraded = async () => {
      if (!dbRef.current || !homework || !currentSubmission || state !== "confirm_grade") {
        setIsAlreadyGraded(false);
        return;
      }
      const gradedCount = await countGradedQuestions(
        dbRef.current,
        currentSubmission.student.studentId,
        homework.id
      );
      setIsAlreadyGraded(gradedCount >= homework.questions.length);
    };
    checkGraded();
  }, [dbRef, homework, currentSubmission, state]);

  // Handle spec path submission
  const handleSpecSubmit = async (value: string) => {
    setError(null);
    setSpecPath(value);
    setState("loading");
    try {
      const hw = await readHomeworkSpec(value);
      setHomework(hw);
      setState("input_folder");
    } catch (err) {
      setError(`Failed to load spec: ${err}`);
      setState("input_spec");
    }
  };

  // Handle folder path submission
  const handleFolderSubmit = async (value: string) => {
    setError(null);
    setState("loading");
    try {
      const subs = await readSubmissions(value);
      if (subs.length === 0) {
        setError("No submissions found in folder");
        setState("input_folder");
        return;
      }
      setSubmissions(subs);
      if (homework) {
        await initializeApp(homework);
      }
      setState("confirm_grade");
    } catch (err) {
      setError(`Failed to load submissions: ${err}`);
      setState("input_folder");
    }
  };

  // Handle Y/N input for confirming grading
  useInput(
    (input, key) => {
      if (state !== "confirm_grade") return;

      if (input.toLowerCase() === "y" || key.return) {
        setMessages([]);
        gradeCurrentStudent();
      } else if (input.toLowerCase() === "n") {
        const nextIndex = currentIndex + 1;
        if (nextIndex >= totalStudents) {
          cleanupApp();
          setState("done");
        } else {
          setCurrentIndex(nextIndex);
          // Stay in confirm_grade for the next student
        }
      } else if (input.toLowerCase() === "q" || key.escape) {
        cleanupApp();
        setCurrentMode(null);
      }
    },
    { isActive: state === "confirm_grade" }
  );

  // Handle Y/N input for moving to next student
  useInput(
    (input, key) => {
      if (state !== "waiting_confirm") return;

      if (input.toLowerCase() === "y" || key.return) {
        const nextIndex = currentIndex + 1;
        if (nextIndex >= totalStudents) {
          cleanupApp();
          setState("done");
        } else {
          setCurrentIndex(nextIndex);
          setState("confirm_grade");
        }
      } else if (input.toLowerCase() === "q" || key.escape) {
        cleanupApp();
        setCurrentMode(null);
      }
    },
    { isActive: state === "waiting_confirm" }
  );

  // Handle Shift+Tab to toggle auto mode
  useInput(
    (_input, key) => {
      if (key.shift && key.tab) {
        setIsAutoMode((prev) => !prev);
      }
    },
    {
      isActive:
        state === "confirm_grade" ||
        state === "waiting_confirm" ||
        state === "grading",
    }
  );

  // Auto mode: automatically start grading or skip in confirm_grade state
  useEffect(() => {
    if (state !== "confirm_grade" || !isAutoMode) {
      autoModeTriggeredRef.current = false;
      return;
    }

    // Prevent double triggering
    if (autoModeTriggeredRef.current) return;
    autoModeTriggeredRef.current = true;

    // Check graded status directly in the effect to avoid stale state issues
    const checkAndProceed = async () => {
      if (!dbRef.current || !homework || !currentSubmission) return;

      const gradedCount = await countGradedQuestions(
        dbRef.current,
        currentSubmission.student.studentId,
        homework.id
      );
      const isGraded = gradedCount >= homework.questions.length;

      if (isGraded) {
        // Skip to next student
        const nextIndex = currentIndex + 1;
        if (nextIndex >= totalStudents) {
          cleanupApp();
          setState("done");
        } else {
          setCurrentIndex(nextIndex);
        }
      } else {
        // Start grading
        setMessages([]);
        gradeCurrentStudent();
      }
    };

    checkAndProceed();
  }, [
    state,
    isAutoMode,
    currentSubmission,
    homework,
    dbRef,
    currentIndex,
    totalStudents,
    cleanupApp,
    setState,
    setCurrentIndex,
    setMessages,
    gradeCurrentStudent,
  ]);

  // Auto mode: 2-second countdown in waiting_confirm state
  useEffect(() => {
    if (state !== "waiting_confirm" || !isAutoMode) {
      setCountdown(0);
      return;
    }

    // Start countdown at 2 seconds
    setCountdown(2);

    const countdownInterval = setInterval(() => {
      setCountdown((prev) => {
        if (prev <= 1) {
          clearInterval(countdownInterval);
          return 0;
        }
        return prev - 1;
      });
    }, 1000);

    // After 2 seconds, move to next student
    const moveTimer = setTimeout(() => {
      const nextIndex = currentIndex + 1;
      if (nextIndex >= totalStudents) {
        cleanupApp();
        setState("done");
      } else {
        setCurrentIndex(nextIndex);
        setState("confirm_grade");
      }
    }, 2000);

    return () => {
      clearInterval(countdownInterval);
      clearTimeout(moveTimer);
    };
  }, [
    state,
    isAutoMode,
    currentIndex,
    totalStudents,
    cleanupApp,
    setState,
    setCurrentIndex,
  ]);

  // Handle exit to mode selection
  const handleExit = () => {
    cleanupApp();
    setCurrentMode(null);
  };

  // Render based on state
  if (state === "input_spec") {
    return <SpecInputView error={error} onSubmit={handleSpecSubmit} onExit={handleExit} />;
  }

  if (state === "input_folder" && homework) {
    return (
      <FolderInputView
        homeworkTitle={homework.title}
        error={error}
        onSubmit={handleFolderSubmit}
        onExit={handleExit}
      />
    );
  }

  if (state === "loading") {
    return <LoadingView />;
  }

  if (state === "confirm_grade" && currentSubmission && homework) {
    return (
      <ConfirmGradeView
        currentIndex={currentIndex}
        totalStudents={totalStudents}
        submission={currentSubmission}
        isAlreadyGraded={isAlreadyGraded}
        currentGrades={currentGrades}
        maxScore={maxScore}
        model={model}
        isAutoMode={isAutoMode}
      />
    );
  }

  if (state === "grading" && currentSubmission && homework) {
    return (
      <GradingView
        currentIndex={currentIndex}
        totalStudents={totalStudents}
        submission={currentSubmission}
        currentGrades={currentGrades}
        maxScore={maxScore}
        messages={messages}
        scrollViewHeight={SCROLL_VIEW_HEIGHT}
        model={model}
        error={error}
        isAutoMode={isAutoMode}
      />
    );
  }

  if (state === "waiting_confirm" && completedStudent && homework) {
    return (
      <ConfirmToNextView
        currentIndex={currentIndex}
        totalStudents={totalStudents}
        student={completedStudent}
        homework={homework}
        maxScore={maxScore}
        scrollViewHeight={SCROLL_VIEW_HEIGHT}
        model={model}
        usage={currentUsage}
        isAutoMode={isAutoMode}
        countdown={countdown}
      />
    );
  }

  if (state === "done") {
    return <CompletedView totalStudents={totalStudents} dbPath={DB_PATH} />;
  }

  return null;
}
