import { useState, useMemo } from "react";
import type { LanguageModel } from "ai";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { GraderFunction } from "./agent/grader";
import { AppProvider, type AppMode } from "./context/app-context";
import { GradingProvider } from "./context/grading-context";
import { ViewProvider } from "./context/view-context";
import { ExportProvider } from "./context/export-context";
import { UsageProvider } from "./context/usage-context";
import { GradingContent } from "./pages/GradingContent";
import { ViewContent } from "./pages/ViewContent";
import { ExportContent } from "./pages/ExportContent";
import { UsageContent } from "./pages/UsageContent";
import { useAppContext } from "./hooks/use-app-context";
import { ModeSelector } from "./pages/ModeSelector";
import { ModelSelector } from "./pages/ModelSelector";
import { createModel } from "./models";
import type { DB } from "./db";
import type { Homework, Submission } from "./schema";

const queryClient = new QueryClient();

interface SimpleGraderProps {
  model?: LanguageModel;
  db?: DB;
  /** Custom grader function for testing */
  grader?: GraderFunction;
  /** Skip sandbox creation for testing */
  skipSandbox?: boolean;
  /** Initial mode for testing (skips mode selector) */
  initialMode?: AppMode;
  /** Pre-selected model key (skips the TUI model picker) */
  initialModelKey?: string;
  /** Initial homework for testing (skips input_spec state) */
  initialHomework?: Homework;
  /** Initial submissions for testing (skips input_folder state) */
  initialSubmissions?: Submission[];
}

export function SimpleGrader({
  model: modelProp,
  db,
  grader,
  skipSandbox,
  initialMode,
  initialModelKey,
  initialHomework,
  initialSubmissions,
}: SimpleGraderProps) {
  // Track the chosen model key. undefined => the TUI picker hasn't run yet.
  const [modelKey, setModelKey] = useState<string | undefined>(initialModelKey);

  // An explicit model prop (tests) or initialMode (tests) skips the picker.
  const skipPicker = modelProp !== undefined || initialMode !== undefined;
  const needsPicker = !skipPicker && modelKey === undefined;

  const model = useMemo(
    () => (modelProp !== undefined ? modelProp : modelKey ? createModel(modelKey) : undefined),
    [modelProp, modelKey]
  );

  if (needsPicker) {
    return (
      <ModelSelector onSelect={setModelKey} initialKey={initialModelKey} />
    );
  }

  return (
    <QueryClientProvider client={queryClient}>
      <AppProvider db={db} skipSandbox={skipSandbox} initialMode={initialMode}>
        <GradingProvider
          model={model}
          grader={grader}
          initialHomework={initialHomework}
          initialSubmissions={initialSubmissions}
        >
          <ViewProvider>
            <ExportProvider>
              <UsageProvider>
                <Content model={model} />
              </UsageProvider>
            </ExportProvider>
          </ViewProvider>
        </GradingProvider>
      </AppProvider>
    </QueryClientProvider>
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
    case "view":
      return <ViewContent />;
    case "export":
      return <ExportContent />;
    case "usage":
      return <UsageContent />;
    default:
      return null;
  }
}
