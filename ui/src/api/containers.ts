import { localPost } from "./passkeys";

export interface ContainerSettings {
  enabled: boolean;
  runtime: string;
  image: string;
  capacity: number;
}

interface Resource {
  id: string;
  attemptId?: string;
  runtime: string;
  image: string;
  digest: string;
  status: string;
}

export interface GradingAttempt {
  id: string;
  homework: string;
  student: string;
  status: string;
  startedAt: number;
  finishedAt?: number;
  exitCode?: number;
}

export interface ContainerDiagnostics {
  settings: ContainerSettings;
  admitting: boolean;
  phase: string;
  detail?: string;
  digest?: string;
  runtimeHealth: string;
  resources: Resource[];
  attempts: GradingAttempt[];
  active: number;
}

export interface LogEntry { seq: number; stream: string; text: string }
export interface AttemptLog {
  entries: LogEntry[];
  truncated: boolean;
  status: string;
  exitCode?: number;
  next: number;
}

export const containers = {
  diagnostics: () => localPost<ContainerDiagnostics>("/api/containers", {}, "GET"),
  test: (settings: ContainerSettings) => localPost<{ digest: string }>("/api/containers/test", settings),
  configure: (settings: ContainerSettings, cancelActive: boolean) =>
    localPost<ContainerDiagnostics>("/api/containers/settings", { settings, cancelActive }, "PUT"),
  retry: () => localPost<ContainerDiagnostics>("/api/containers/retry"),
  logs: (id: string, after: number) =>
    localPost<AttemptLog>(`/api/containers/attempts/${encodeURIComponent(id)}/logs?after=${after}`, {}, "GET"),
};
