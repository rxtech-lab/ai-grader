import type { LanguageModel } from "ai";
import { useApp, useInput } from "ink";
import { CompletedView } from "../components/grading/completed-view";
import { ConfirmToNextView } from "../components/grading/confirm-to-next-view";
import { FolderInputView } from "../components/grading/folder-input-view";
import { GradingView } from "../components/grading/grading-view";
import { LoadingView } from "../components/grading/loading-view";
import { SpecInputView } from "../components/grading/spec-input-view";
import { DB_PATH } from "../db";
import { useAppContext } from "../hooks/use-app-context";
import { useGradingContext } from "../hooks/use-grading-context";
import { readHomeworkSpec, readSubmissions } from "../reader";

const SCROLL_VIEW_HEIGHT = 20;

export interface GradingContentProps {
  model?: LanguageModel;
}

export function GradingContent({ model }: GradingContentProps) {
  const { exit } = useApp();
  const { initializeApp, cleanupApp } = useAppContext();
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
    error,
    setError,
    assistantMessage,
    currentSubmission,
    totalStudents,
    maxScore,
  } = useGradingContext();

  // Handle spec path submission
  const handleSpecSubmit = async (value: string) => {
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
    setState("loading");
    try {
      const subs = await readSubmissions(value);
      if (subs.length === 0) {
        setError("No PDF submissions found in folder");
        setState("input_folder");
        return;
      }
      setSubmissions(subs);
      if (homework) {
        await initializeApp(homework);
      }
      setState("grading");
    } catch (err) {
      setError(`Failed to load submissions: ${err}`);
      setState("input_folder");
    }
  };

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
          setState("grading");
        }
      } else if (input.toLowerCase() === "q") {
        cleanupApp();
        exit();
      }
    },
    { isActive: state === "waiting_confirm" }
  );

  // Render based on state
  if (state === "input_spec") {
    return <SpecInputView error={error} onSubmit={handleSpecSubmit} />;
  }

  if (state === "input_folder" && homework) {
    return (
      <FolderInputView
        homeworkTitle={homework.title}
        error={error}
        onSubmit={handleFolderSubmit}
      />
    );
  }

  if (state === "loading") {
    return <LoadingView />;
  }

  if (state === "grading" && currentSubmission && homework) {
    return (
      <GradingView
        currentIndex={currentIndex}
        totalStudents={totalStudents}
        submission={currentSubmission}
        currentGrades={currentGrades}
        maxScore={maxScore}
        assistantMessage={assistantMessage}
        scrollViewHeight={SCROLL_VIEW_HEIGHT}
        model={model}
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
      />
    );
  }

  if (state === "done") {
    return <CompletedView totalStudents={totalStudents} dbPath={DB_PATH} />;
  }

  return null;
}
