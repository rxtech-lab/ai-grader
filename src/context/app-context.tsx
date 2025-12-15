import type { Sandbox } from "@vercel/sandbox";
import {
  createContext,
  useRef,
  useCallback,
  type ReactNode,
  type RefObject,
  useState,
  type Dispatch,
  type SetStateAction,
} from "react";
import type { DB } from "../db";
import { getDb, ensureHomework } from "../agent/writer";
import { createGradingSandbox } from "../agent/tools";
import type { Homework } from "../schema";

export type AppMode = "grade" | "export" | "view";

export interface AppContextValue {
  sandboxRef: RefObject<Sandbox | null>;
  dbRef: RefObject<DB | null>;
  isGradingRef: RefObject<boolean>;
  abortControllerRef: RefObject<AbortController | null>;
  currentMode: AppMode | null;
  setCurrentMode: Dispatch<SetStateAction<AppMode | null>>;
  initializeApp: (homework: Homework) => Promise<void>;
  cleanupApp: () => void;
}

export const AppContext = createContext<AppContextValue | null>(null);

interface AppProviderProps {
  children: ReactNode;
}

export function AppProvider({ children }: AppProviderProps) {
  const sandboxRef = useRef<Sandbox | null>(null);
  const dbRef = useRef<DB | null>(null);
  const isGradingRef = useRef(false);
  const abortControllerRef = useRef<AbortController | null>(null);
  const [currentMode, setCurrentMode] = useState<AppMode | null>(null);

  const initializeApp = useCallback(async (homework: Homework) => {
    const db = getDb();
    dbRef.current = db;
    ensureHomework(db, homework);
    sandboxRef.current = await createGradingSandbox();
  }, []);

  const cleanupApp = useCallback(() => {
    if (sandboxRef.current) {
      sandboxRef.current.stop();
    }
    if (abortControllerRef.current) {
      abortControllerRef.current.abort();
      abortControllerRef.current = null;
    }
  }, []);

  return (
    <AppContext.Provider
      value={{
        sandboxRef,
        dbRef,
        isGradingRef,
        abortControllerRef,
        currentMode,
        setCurrentMode,
        initializeApp,
        cleanupApp,
      }}
    >
      {children}
    </AppContext.Provider>
  );
}
