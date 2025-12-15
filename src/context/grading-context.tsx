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
import { gradeSubmission, type GraderFunction } from "../agent/grader";
import { DB_PATH, saveGrade } from "../agent/writer";
import { isAllQuestionsGraded, subscribeToGradedQuestion } from "../db/queries";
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
  | "confirm_grade"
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
  gradeCurrentStudent: () => Promise<void>;
}

export const GradingContext = createContext<GradingContextValue | null>(null);

interface GradingProviderProps {
  children: ReactNode;
  model?: LanguageModel;
  /** Custom grader function for testing (defaults to gradeSubmission) */
  grader?: GraderFunction;
  /** Initial homework for testing (skips input_spec state) */
  initialHomework?: Homework;
  /** Initial submissions for testing (skips input_folder state) */
  initialSubmissions?: Submission[];
}

export function GradingProvider({
  children,
  model,
  grader,
  initialHomework,
  initialSubmissions,
}: GradingProviderProps) {
  const { sandboxRef, dbRef, isGradingRef, abortControllerRef } =
    useAppContext();

  // Determine initial state based on provided test data
  const getInitialState = (): AppState => {
    if (initialHomework && initialSubmissions) {
      // If no submissions, go directly to done
      if (initialSubmissions.length === 0) return "done";
      return "confirm_grade";
    }
    if (initialHomework) return "input_folder";
    return "input_spec";
  };

  const [state, setState] = useState<AppState>(getInitialState);
  const [specPath, setSpecPath] = useState("");
  const [homework, setHomework] = useState<Homework | null>(
    initialHomework ?? null
  );
  const [submissions, setSubmissions] = useState<Submission[]>(
    initialSubmissions ?? []
  );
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
        // Use custom grader if provided, otherwise use default
        const graderFn = grader ?? gradeSubmission;
        const generator = graderFn(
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
      grader,
      isGradingRef,
      handleGradingEvent,
    ]
  );

  // Function to grade the current student (called from GradingContent on confirm)
  // Note: When user confirms with 'y', we always grade (even if already graded = regrade)
  // The skip logic for already-graded students is handled by 'n' input in GradingContent
  const gradeCurrentStudent = useCallback(async () => {
    if (!currentSubmission || isGradingRef.current) return;
    if (!homework) return;
    isGradingRef.current = true;
    setState("grading");
    await gradeStudent(currentSubmission);
  }, [currentSubmission, isGradingRef, gradeStudent, homework]);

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
          dbRef.current!,
          currentSubmission.student.studentId,
          homework.id,
          abortController.signal
        )) {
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
        gradeCurrentStudent,
      }}
    >
      {children}
    </GradingContext.Provider>
  );
}
