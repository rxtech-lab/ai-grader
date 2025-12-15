import type { LanguageModel } from "ai";
import type { GraderFunction } from "./agent/grader";
import { AppProvider, type AppMode } from "./context/app-context";
import { GradingProvider } from "./context/grading-context";
import { GradingContent } from "./pages/GradingContent";
import { useAppContext } from "./hooks/use-app-context";
import { ModeSelector } from "./pages/ModeSelector";
import type { DB } from "./db";
import type { Homework, Submission } from "./schema";

interface SimpleGraderProps {
  model?: LanguageModel;
  db?: DB;
  /** Custom grader function for testing */
  grader?: GraderFunction;
  /** Skip sandbox creation for testing */
  skipSandbox?: boolean;
  /** Initial mode for testing (skips mode selector) */
  initialMode?: AppMode;
  /** Initial homework for testing (skips input_spec state) */
  initialHomework?: Homework;
  /** Initial submissions for testing (skips input_folder state) */
  initialSubmissions?: Submission[];
}

export function SimpleGrader({
  model,
  db,
  grader,
  skipSandbox,
  initialMode,
  initialHomework,
  initialSubmissions,
}: SimpleGraderProps) {
  return (
    <AppProvider db={db} skipSandbox={skipSandbox} initialMode={initialMode}>
      <GradingProvider
        model={model}
        grader={grader}
        initialHomework={initialHomework}
        initialSubmissions={initialSubmissions}
      >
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
