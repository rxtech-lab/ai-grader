import {
  createContext,
  useState,
  useCallback,
  type ReactNode,
  type Dispatch,
  type SetStateAction,
} from "react";
import type { Homework } from "../schema";

export type UsageState = "select_homework" | "student_usage";

export interface UsageContextValue {
  state: UsageState;
  setState: Dispatch<SetStateAction<UsageState>>;
  selectedHomework: Homework | null;
  setSelectedHomework: Dispatch<SetStateAction<Homework | null>>;
  goBack: () => void;
}

export const UsageContext = createContext<UsageContextValue | null>(null);

interface UsageProviderProps {
  children: ReactNode;
  /** Initial state for testing */
  initialState?: UsageState;
  /** Initial homework for testing */
  initialHomework?: Homework;
}

export function UsageProvider({
  children,
  initialState,
  initialHomework,
}: UsageProviderProps) {
  const [state, setState] = useState<UsageState>(
    initialState ?? "select_homework"
  );
  const [selectedHomework, setSelectedHomework] = useState<Homework | null>(
    initialHomework ?? null
  );

  const goBack = useCallback(() => {
    switch (state) {
      case "student_usage":
        setSelectedHomework(null);
        setState("select_homework");
        break;
      default:
        break;
    }
  }, [state]);

  return (
    <UsageContext.Provider
      value={{
        state,
        setState,
        selectedHomework,
        setSelectedHomework,
        goBack,
      }}
    >
      {children}
    </UsageContext.Provider>
  );
}
