import type { Sandbox } from "@vercel/sandbox";
import {
  createContext,
  useRef,
  useCallback,
  useEffect,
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

export type AppMode = "grade" | "export" | "view" | "usage";

export interface AppContextValue {
  sandboxRef: RefObject<Sandbox | null>;
  dbRef: RefObject<DB | null>;
  isGradingRef: RefObject<boolean>;
  abortControllerRef: RefObject<AbortController | null>;
  currentMode: AppMode | null;
  setCurrentMode: Dispatch<SetStateAction<AppMode | null>>;
  initializeApp: (homework: Homework) => Promise<void>;
  cleanupApp: () => void;
  isDbReady: boolean;
}

export const AppContext = createContext<AppContextValue | null>(null);

interface AppProviderProps {
  children: ReactNode;
  db?: DB;
  /** Skip sandbox creation for testing */
  skipSandbox?: boolean;
  /** Initial mode for testing (skips mode selector) */
  initialMode?: AppMode;
}

export function AppProvider({
  children,
  db,
  skipSandbox,
  initialMode,
}: AppProviderProps) {
  // Initialize refs synchronously so they're available on first render
  const sandboxRef = useRef<Sandbox | null>(
    skipSandbox ? ({} as Sandbox) : null
  );
  const dbRef = useRef<DB | null>(db ?? null);
  const isGradingRef = useRef(false);
  const abortControllerRef = useRef<AbortController | null>(null);
  const [currentMode, setCurrentMode] = useState<AppMode | null>(
    initialMode ?? null
  );
  const [isDbReady, setIsDbReady] = useState(!!db);

  // Initialize database when any mode is selected
  useEffect(() => {
    if (currentMode && !dbRef.current) {
      dbRef.current = db ?? getDb();
      setIsDbReady(true);
    }
  }, [currentMode, db]);

  const initializeApp = useCallback(
    async (homework: Homework) => {
      // If a db is provided, use it, otherwise create a new one
      const currentDb = db ?? getDb();
      dbRef.current = currentDb;
      ensureHomework(currentDb, homework);

      if (skipSandbox) {
        // Create a mock sandbox for testing
        sandboxRef.current = {} as Sandbox;
      } else {
        sandboxRef.current = await createGradingSandbox();
      }
    },
    [db, skipSandbox]
  );

  const cleanupApp = useCallback(() => {
    if (sandboxRef.current && typeof sandboxRef.current.stop === "function") {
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
        isDbReady,
      }}
    >
      {children}
    </AppContext.Provider>
  );
}
