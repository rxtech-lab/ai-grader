import {
  createContext,
  useState,
  useCallback,
  type ReactNode,
  type Dispatch,
  type SetStateAction,
} from "react";
import type { Homework } from "../schema";
import type { ExportRow, ExportScope, ExportFormat } from "../lib/exporters";

export type ExportState =
  | "select_homework"
  | "select_scope"
  | "select_format"
  | "preview"
  | "confirm_location"
  | "exporting"
  | "done";

export interface ExportContextValue {
  state: ExportState;
  setState: Dispatch<SetStateAction<ExportState>>;
  selectedHomework: Homework | null;
  setSelectedHomework: Dispatch<SetStateAction<Homework | null>>;
  exportScope: ExportScope;
  setExportScope: Dispatch<SetStateAction<ExportScope>>;
  exportFormat: ExportFormat;
  setExportFormat: Dispatch<SetStateAction<ExportFormat>>;
  exportPath: string;
  setExportPath: Dispatch<SetStateAction<string>>;
  exportData: ExportRow[] | null;
  setExportData: Dispatch<SetStateAction<ExportRow[] | null>>;
  exportError: string | null;
  setExportError: Dispatch<SetStateAction<string | null>>;
  exportedFilePath: string | null;
  setExportedFilePath: Dispatch<SetStateAction<string | null>>;
  goBack: () => void;
  reset: () => void;
}

export const ExportContext = createContext<ExportContextValue | null>(null);

interface ExportProviderProps {
  children: ReactNode;
  /** Initial state for testing */
  initialState?: ExportState;
  /** Initial homework for testing */
  initialHomework?: Homework;
}

export function ExportProvider({
  children,
  initialState,
  initialHomework,
}: ExportProviderProps) {
  const [state, setState] = useState<ExportState>(
    initialState ?? "select_homework"
  );
  const [selectedHomework, setSelectedHomework] = useState<Homework | null>(
    initialHomework ?? null
  );
  const [exportScope, setExportScope] = useState<ExportScope>("graded_only");
  const [exportFormat, setExportFormat] = useState<ExportFormat>("csv");
  const [exportPath, setExportPath] = useState("");
  const [exportData, setExportData] = useState<ExportRow[] | null>(null);
  const [exportError, setExportError] = useState<string | null>(null);
  const [exportedFilePath, setExportedFilePath] = useState<string | null>(null);

  const goBack = useCallback(() => {
    switch (state) {
      case "select_scope":
        setSelectedHomework(null);
        setState("select_homework");
        break;
      case "select_format":
        setState("select_scope");
        break;
      case "preview":
        setExportData(null);
        setState("select_format");
        break;
      case "confirm_location":
        setState("preview");
        break;
      case "done":
        // Reset and go back to start
        reset();
        break;
      // Cannot go back from exporting state
      default:
        break;
    }
  }, [state]);

  const reset = useCallback(() => {
    setState("select_homework");
    setSelectedHomework(null);
    setExportScope("graded_only");
    setExportFormat("csv");
    setExportPath("");
    setExportData(null);
    setExportError(null);
    setExportedFilePath(null);
  }, []);

  return (
    <ExportContext.Provider
      value={{
        state,
        setState,
        selectedHomework,
        setSelectedHomework,
        exportScope,
        setExportScope,
        exportFormat,
        setExportFormat,
        exportPath,
        setExportPath,
        exportData,
        setExportData,
        exportError,
        setExportError,
        exportedFilePath,
        setExportedFilePath,
        goBack,
        reset,
      }}
    >
      {children}
    </ExportContext.Provider>
  );
}
