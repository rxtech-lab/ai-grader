import { useContext } from "react";
import { ExportContext, type ExportContextValue } from "../context/export-context";

export function useExportContext(): ExportContextValue {
  const context = useContext(ExportContext);
  if (!context) {
    throw new Error("useExportContext must be used within an ExportProvider");
  }
  return context;
}
