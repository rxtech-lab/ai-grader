import {
  createContext,
  useState,
  useCallback,
  type ReactNode,
  type Dispatch,
  type SetStateAction,
} from "react";
import type { Homework } from "../schema";

export type ViewState =
  | "select_homework"
  | "student_list"
  | "student_detail"
  | "question_detail"
  | "edit_score"
  | "confirm_edit";

export interface ViewContextValue {
  state: ViewState;
  setState: Dispatch<SetStateAction<ViewState>>;
  selectedHomework: Homework | null;
  setSelectedHomework: Dispatch<SetStateAction<Homework | null>>;
  selectedStudentId: string | null;
  setSelectedStudentId: Dispatch<SetStateAction<string | null>>;
  selectedQuestionIndex: number | null;
  setSelectedQuestionIndex: Dispatch<SetStateAction<number | null>>;
  searchQuery: string;
  setSearchQuery: Dispatch<SetStateAction<string>>;
  isSearching: boolean;
  setIsSearching: Dispatch<SetStateAction<boolean>>;
  editScore: string;
  setEditScore: Dispatch<SetStateAction<string>>;
  originalScore: number;
  setOriginalScore: Dispatch<SetStateAction<number>>;
  maxScore: number;
  setMaxScore: Dispatch<SetStateAction<number>>;
  studentListIndex: number;
  setStudentListIndex: Dispatch<SetStateAction<number>>;
  studentListScrollOffset: number;
  setStudentListScrollOffset: Dispatch<SetStateAction<number>>;
  goBack: () => void;
}

export const ViewContext = createContext<ViewContextValue | null>(null);

interface ViewProviderProps {
  children: ReactNode;
  /** Initial state for testing */
  initialState?: ViewState;
  /** Initial homework for testing */
  initialHomework?: Homework;
}

export function ViewProvider({
  children,
  initialState,
  initialHomework,
}: ViewProviderProps) {
  const [state, setState] = useState<ViewState>(
    initialState ?? "select_homework"
  );
  const [selectedHomework, setSelectedHomework] = useState<Homework | null>(
    initialHomework ?? null
  );
  const [selectedStudentId, setSelectedStudentId] = useState<string | null>(
    null
  );
  const [selectedQuestionIndex, setSelectedQuestionIndex] = useState<
    number | null
  >(null);
  const [searchQuery, setSearchQuery] = useState("");
  const [isSearching, setIsSearching] = useState(false);
  const [editScore, setEditScore] = useState("");
  const [originalScore, setOriginalScore] = useState(0);
  const [maxScore, setMaxScore] = useState(0);
  const [studentListIndex, setStudentListIndex] = useState(0);
  const [studentListScrollOffset, setStudentListScrollOffset] = useState(0);
  const goBack = useCallback(() => {
    switch (state) {
      case "student_list":
        setSelectedHomework(null);
        setSearchQuery("");
        setStudentListIndex(0);
        setStudentListScrollOffset(0);
        setState("select_homework");
        break;
      case "student_detail":
        setSelectedStudentId(null);
        setState("student_list");
        break;
      case "question_detail":
        setSelectedQuestionIndex(null);
        setState("student_detail");
        break;
      case "edit_score":
        setEditScore("");
        setState("question_detail");
        break;
      case "confirm_edit":
        setState("edit_score");
        break;
      default:
        break;
    }
  }, [state]);

  return (
    <ViewContext.Provider
      value={{
        state,
        setState,
        selectedHomework,
        setSelectedHomework,
        selectedStudentId,
        setSelectedStudentId,
        selectedQuestionIndex,
        setSelectedQuestionIndex,
        searchQuery,
        setSearchQuery,
        isSearching,
        setIsSearching,
        editScore,
        setEditScore,
        originalScore,
        setOriginalScore,
        maxScore,
        setMaxScore,
        studentListIndex,
        setStudentListIndex,
        studentListScrollOffset,
        setStudentListScrollOffset,
        goBack,
      }}
    >
      {children}
    </ViewContext.Provider>
  );
}
