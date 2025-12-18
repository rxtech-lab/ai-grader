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
import {
  isAllQuestionsGraded,
  subscribeToGradedQuestion,
  getStudentGrades,
} from "../db/queries";
import type {
  GradeQuestion,
  GradingEvent,
  GradingMessage,
  Homework,
  Student,
  Submission,
  Usage,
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
  currentUsage: Usage | null;
  setCurrentUsage: Dispatch<SetStateAction<Usage | null>>;
  error: string | null;
  setError: Dispatch<SetStateAction<string | null>>;
  messages: GradingMessage[];
  setMessages: Dispatch<SetStateAction<GradingMessage[]>>;
  currentSubmission: Submission | undefined;
  totalStudents: number;
  maxScore: number;
  gradeCurrentStudent: () => Promise<void>;
  isAutoMode: boolean;
  setIsAutoMode: Dispatch<SetStateAction<boolean>>;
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
  const [currentUsage, setCurrentUsage] = useState<Usage | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [messages, setMessages] = useState<GradingMessage[]>([]);
  const [isAutoMode, setIsAutoMode] = useState(false);

  const currentSubmission = submissions[currentIndex];
  const totalStudents = submissions.length;
  const maxScore =
    homework?.questions.reduce((sum, q) => sum + q.totalPoints, 0) || 0;

  const handleGradingEvent = useCallback(
    async (event: GradingEvent) => {
      switch (event.type) {
        case "text_delta":
          setMessages((prev) => {
            const last = prev[prev.length - 1];
            if (last?.type === "text") {
              // Append to existing text message
              return [
                ...prev.slice(0, -1),
                {
                  ...last,
                  content: (last.content ?? "") + (event.textDelta ?? ""),
                },
              ];
            }
            // Create new text message
            return [
              ...prev,
              {
                id: crypto.randomUUID(),
                type: "text" as const,
                content: event.textDelta ?? "",
                timestamp: Date.now(),
              },
            ];
          });
          break;
        case "tool_use_call":
          if (event.toolUseCall) {
            setMessages((prev) => {
              // Check if we already have this tool call (update with args)
              const existingIndex = prev.findIndex(
                (m) =>
                  m.type === "tool_call" &&
                  m.toolCallId === event.toolUseCall!.id
              );
              if (existingIndex >= 0) {
                // Update existing tool call with new args
                const updated = [...prev];
                updated[existingIndex] = {
                  ...updated[existingIndex]!,
                  toolInput: event.toolUseCall!.args,
                };
                return updated;
              }
              // Create new tool call message
              return [
                ...prev,
                {
                  id: event.toolUseCall!.id,
                  type: "tool_call" as const,
                  toolCallId: event.toolUseCall!.id,
                  toolName: event.toolUseCall!.name,
                  toolInput: event.toolUseCall!.args,
                  timestamp: Date.now(),
                },
              ];
            });
          }
          break;
        case "tool_use_result":
          if (event.toolUseResult) {
            setMessages((prev) => [
              ...prev,
              {
                id: crypto.randomUUID(),
                type: "tool_result" as const,
                toolCallId: event.toolUseResult!.id,
                toolName: event.toolUseResult!.name,
                toolResult: event.toolUseResult!.result,
                isError: event.toolUseResult!.isError,
                timestamp: Date.now(),
              },
            ]);
          }
          break;
        case "usage":
          if (event.usage) {
            setCurrentUsage(event.usage);
          }
          break;
        case "complete":
          if (event.student && homework && dbRef.current) {
            setCompletedStudent(event.student);
            await saveGrade(dbRef.current, event.student, homework);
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
      setCurrentUsage(null);
      setMessages([]);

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
          await handleGradingEvent(event);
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
                action: "replace",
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

  // Load existing grades from DB when current submission changes
  useEffect(() => {
    const loadExistingGrades = async () => {
      if (!currentSubmission || !homework || !dbRef.current) return;

      const existingGrades = await getStudentGrades(
        dbRef.current,
        currentSubmission.student.studentId,
        homework.id
      );

      if (existingGrades.length > 0) {
        const grades: GradeQuestion[] = existingGrades
          .filter((g) => g.gradedQuestion.gradedAt !== null)
          .map((g) => ({
            index: g.question.index,
            score: g.gradedQuestion.score,
            feedback: g.gradedQuestion.feedback || "",
            action: "replace" as const,
          }));
        setCurrentGrades(grades);
      } else {
        setCurrentGrades([]);
      }
    };

    loadExistingGrades();
  }, [currentSubmission, homework, dbRef]);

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
        currentUsage,
        setCurrentUsage,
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
      }}
    >
      {children}
    </GradingContext.Provider>
  );
}
