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

export interface RuntimeInfo {
  runtime: string;
  name: string;
  supported: boolean;
  installed: boolean;
  running: boolean;
  installable?: boolean;
  version?: string;
  detail?: string;
}

export interface ContainerImage {
  reference: string;
  id: string;
  digest?: string;
  size?: string;
  created?: string;
}

export const containers = {
  diagnostics: () => localPost<ContainerDiagnostics>("/api/containers", {}, "GET"),
  test: (settings: ContainerSettings) => localPost<{ digest: string }>("/api/containers/test", settings),
  configure: (settings: ContainerSettings, cancelActive: boolean) =>
    localPost<ContainerDiagnostics>("/api/containers/settings", { settings, cancelActive }, "PUT"),
  runtimes: () => localPost<RuntimeInfo[]>("/api/containers/runtimes", {}, "GET"),
  startRuntime: (runtime: string) => localPost<RuntimeInfo[]>(`/api/containers/runtimes/${encodeURIComponent(runtime)}/start`),
  installRuntime: (runtime: string) => localPost<RuntimeInfo[]>(`/api/containers/runtimes/${encodeURIComponent(runtime)}/install`),
  images: (runtime: string) => localPost<ContainerImage[]>(`/api/containers/images?runtime=${encodeURIComponent(runtime)}`, {}, "GET"),
  /** Installs the image only when the runtime does not have it yet. */
  ensure: (runtime: string, image: string) => localPost<{ digest: string }>("/api/containers/pull", { runtime, image }),
  /** Downloads the latest copy of the image from its registry. */
  pull: (runtime: string, image: string) => localPost<{ digest: string }>("/api/containers/images/pull", { runtime, image }),
  removeImage: (runtime: string, image: string) => localPost<object>("/api/containers/images/remove", { runtime, image }),
  retry: () => localPost<ContainerDiagnostics>("/api/containers/retry"),
  logs: (id: string, after: number) =>
    localPost<AttemptLog>(`/api/containers/attempts/${encodeURIComponent(id)}/logs?after=${after}`, {}, "GET"),
};
