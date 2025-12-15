import type { LanguageModel } from "ai";
import { AppProvider } from "./context/app-context";
import { GradingProvider } from "./context/grading-context";
import { GradingContent } from "./pages/GradingContent";
import { useAppContext } from "./hooks/use-app-context";
import { ModeSelector } from "./pages/ModeSelector";

interface SimpleGraderProps {
  model?: LanguageModel;
}

export function SimpleGrader({ model }: SimpleGraderProps) {
  return (
    <AppProvider>
      <GradingProvider model={model}>
        <Content model={model} />
      </GradingProvider>
    </AppProvider>
  );
}

function Content({ model }: SimpleGraderProps) {
  const { currentMode } = useAppContext();

  if (!currentMode) {
    return <ModeSelector />;
  }

  switch (currentMode) {
    case "grade":
      return <GradingContent model={model} />;
    // case "export":
    //   return <ExportContent model={model} />;
    // case "view":
    //   return <ViewContent model={model} />;
    default:
      return null;
  }
}
