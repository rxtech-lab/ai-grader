import type { LanguageModel } from "ai";
import {
  createContext,
  useState,
  useEffect,
  useCallback,
  type ReactNode,
  type Dispatch,
  type SetStateAction,
} from "react";
import { gradeSubmission } from "../agent/grader";
import { DB_PATH, saveGrade } from "../agent/writer";
import { subscribeToGradedQuestion } from "../db/queries";
import type {
  GradeQuestion,
  GradingEvent,
  Homework,
  Student,
  Submission,
} from "../schema";
import { useAppContext } from "../hooks/use-app-context";

export type AppState =
  | "input_spec"
  | "input_folder"
  | "loading"
  | "grading"
  | "waiting_confirm"
  | "done";

export interface GradingContextValue {
  state: AppState;
  setState: Dispatch<SetStateAction<AppState>>;
  specPath: string;
  setSpecPath: Dispatch<SetStateAction<string>>;
  homework: Homework | null;
  setHomework: Dispatch<SetStateAction<Homework | null>>;
  submissions: Submission[];
  setSubmissions: Dispatch<SetStateAction<Submission[]>>;
  currentIndex: number;
  setCurrentIndex: Dispatch<SetStateAction<number>>;
  currentGrades: GradeQuestion[];
  setCurrentGrades: Dispatch<SetStateAction<GradeQuestion[]>>;
  completedStudent: Student | null;
  setCompletedStudent: Dispatch<SetStateAction<Student | null>>;
  error: string | null;
  setError: Dispatch<SetStateAction<string | null>>;
  assistantMessage: string;
  setAssistantMessage: Dispatch<SetStateAction<string>>;
  currentSubmission: Submission | undefined;
  totalStudents: number;
  maxScore: number;
}

export const GradingContext = createContext<GradingContextValue | null>(null);

interface GradingProviderProps {
  children: ReactNode;
  model?: LanguageModel;
}

export function GradingProvider({ children, model }: GradingProviderProps) {
  const { sandboxRef, dbRef, isGradingRef, abortControllerRef } =
    useAppContext();

  const [state, setState] = useState<AppState>("input_spec");
  const [specPath, setSpecPath] = useState("");
  const [homework, setHomework] = useState<Homework | null>(null);
  const [submissions, setSubmissions] = useState<Submission[]>([]);
  const [currentIndex, setCurrentIndex] = useState(0);
  const [currentGrades, setCurrentGrades] = useState<GradeQuestion[]>([]);
  const [completedStudent, setCompletedStudent] = useState<Student | null>(
    null
  );
  const [error, setError] = useState<string | null>(null);
  const [assistantMessage, setAssistantMessage] = useState("");

  const currentSubmission = submissions[currentIndex];
  const totalStudents = submissions.length;
  const maxScore =
    homework?.questions.reduce((sum, q) => sum + q.totalPoints, 0) || 0;

  const handleGradingEvent = useCallback(
    (event: GradingEvent) => {
      switch (event.type) {
        case "text_delta":
          setAssistantMessage((prev) => prev + event.textDelta);
          break;
        case "complete":
          if (event.student && homework && dbRef.current) {
            setCompletedStudent(event.student);
            saveGrade(dbRef.current, event.student, homework);
            setState("waiting_confirm");
          }
          break;
        case "error":
          setError(`Grading error: ${event.error?.message}`);
          break;
      }
    },
    [homework, dbRef]
  );

  const gradeStudent = useCallback(
    async (submission: Submission) => {
      if (!homework || !sandboxRef.current) return;

      setCurrentGrades([]);
      setCompletedStudent(null);

      try {
        const generator = gradeSubmission(
          submission,
          homework,
          sandboxRef.current,
          dbRef.current!,
          DB_PATH,
          specPath,
          model
        );
        for await (const event of generator) {
          handleGradingEvent(event);
        }
      } catch (err) {
        setError(`Grading failed: ${err}`);
      } finally {
        isGradingRef.current = false;
      }
    },
    [
      homework,
      sandboxRef,
      dbRef,
      specPath,
      model,
      isGradingRef,
      handleGradingEvent,
    ]
  );

  // Trigger grading when entering grading state
  useEffect(() => {
    if (
      state === "grading" &&
      currentSubmission &&
      homework &&
      sandboxRef.current &&
      !isGradingRef.current
    ) {
      isGradingRef.current = true;
      gradeStudent(currentSubmission);
    }
  }, [
    state,
    currentSubmission,
    homework,
    sandboxRef,
    isGradingRef,
    gradeStudent,
  ]);

  // Subscribe to DB events for grade updates
  useEffect(() => {
    if (
      state !== "grading" ||
      !currentSubmission ||
      !homework ||
      !dbRef.current
    ) {
      return;
    }

    const abortController = new AbortController();
    abortControllerRef.current = abortController;

    const runSubscription = async () => {
      try {
        for await (const event of subscribeToGradedQuestion(
          currentSubmission.student.studentId,
          homework.id,
          abortController.signal
        )) {
          console.log("getting db event", event);
          if (event.type === "updated" || event.type === "created") {
            setCurrentGrades((prev) => [
              ...prev.filter((g) => g.index !== event.questionIndex),
              {
                index: event.questionIndex,
                score: event.gradedQuestion.score,
                feedback: event.gradedQuestion.feedback || "",
              },
            ]);
          }
        }
      } catch {
        // Subscription aborted or errored - ignore
      }
    };

    runSubscription();

    return () => {
      abortController.abort();
      abortControllerRef.current = null;
    };
  }, [state, currentSubmission, homework, dbRef, abortControllerRef]);

  return (
    <GradingContext.Provider
      value={{
        state,
        setState,
        specPath,
        setSpecPath,
        homework,
        setHomework,
        submissions,
        setSubmissions,
        currentIndex,
        setCurrentIndex,
        currentGrades,
        setCurrentGrades,
        completedStudent,
        setCompletedStudent,
        error,
        setError,
        assistantMessage,
        setAssistantMessage,
        currentSubmission,
        totalStudents,
        maxScore,
      }}
    >
      {children}
    </GradingContext.Provider>
  );
}
