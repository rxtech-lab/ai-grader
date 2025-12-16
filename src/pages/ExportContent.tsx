import { Text, useInput } from "ink";
import { useAppContext } from "../hooks/use-app-context";
import { useExportContext } from "../hooks/use-export-context";
import {
  HomeworkSelectView,
  ScopeSelectView,
  FormatSelectView,
  PreviewView,
  LocationInputView,
  ExportingView,
  DoneView,
} from "../components/export";

export function ExportContent() {
  const { dbRef, isDbReady } = useAppContext();
  const { state, goBack } = useExportContext();

  // Global ESC handler for navigation
  useInput(
    (_input, key) => {
      if (
        key.escape &&
        state !== "select_homework" &&
        state !== "exporting"
      ) {
        goBack();
      }
    },
    { isActive: state !== "select_homework" && state !== "exporting" }
  );

  if (!isDbReady || !dbRef.current) {
    return <Text>Loading...</Text>;
  }

  switch (state) {
    case "select_homework":
      return <HomeworkSelectView />;
    case "select_scope":
      return <ScopeSelectView />;
    case "select_format":
      return <FormatSelectView />;
    case "preview":
      return <PreviewView />;
    case "confirm_location":
      return <LocationInputView />;
    case "exporting":
      return <ExportingView />;
    case "done":
      return <DoneView />;
    default:
      return <Text color="red">Invalid state: {state}</Text>;
  }
}
