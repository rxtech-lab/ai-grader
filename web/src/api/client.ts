import { localSession } from "./passkeys";
import type {
  ChatAgent, ChatMessage, ChatSelection, ClassInfo, DirListing, ExportPlan, GradeRecord, Homework, HomeworkSession, Model, Report, RecycledItem,
  SavedExport, Settings, Student, Annotation,
} from "./types";

let generation = "";
export function selectGeneration(value: string) { generation = value; }
export function versionedURL(path: string) {
  return path + (path.includes("?") ? "&" : "?") + "generation=" + encodeURIComponent(generation);
}

export function submissionFileURL(path: string, homeworkGeneration: number) {
  return versionedURL(`${path}?homeworkGeneration=${homeworkGeneration}`);
}

export class ApiError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

async function request<T>(method: string, path: string, body?: unknown, signal?: AbortSignal, confirmation?: string): Promise<T> {
  const res = await fetch(path, {
    method,
    signal,
    headers: { "X-Grader-Generation": generation, "X-Grader-Session": await localSession(), ...(body === undefined ? {} : { "Content-Type": "application/json" }),
      ...(confirmation ? { "X-Grader-Delete-Token": confirmation } : {}) },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  const data = text ? JSON.parse(text) : null;
  if (!res.ok) throw new ApiError(data?.error || res.statusText, res.status);
  return data as T;
}

const get = <T,>(path: string, signal?: AbortSignal) => request<T>("GET", path, undefined, signal);
const post = <T,>(path: string, body: unknown = {}) => request<T>("POST", path, body);
const put = <T,>(path: string, body: unknown) => request<T>("PUT", path, body);

export const hwPath = (classId: number, id: string) => `/api/classes/${classId}/homeworks/${encodeURIComponent(id)}`;

export interface ClassInput {
  name: string;
  courseNumber: string;
  term: string;
  year: number;
  rosterPath?: string;
}

export interface RosterPreview {
  members: Student[];
  name: string;
  courseNumber: string;
  term: string;
  year: number;
  canSuggest: boolean;
}

export interface GitHubStatus {
  configured: boolean;
  unlocked: boolean;
  login?: string;
  source?: "oauth" | "environment";
}

export interface GitHubDeviceCode {
  id: string;
  userCode: string;
  url: string;
  retryIn: number;
}

export const api = {
  beginDelete: (path: string) => post<{ confirmation: string }>("/api/recycle-bin/confirm-delete", { path }),
  recycleBin: (signal?: AbortSignal) => get<RecycledItem[]>("/api/recycle-bin", signal),
  restore: ({ kind, id }: RecycledItem) => post("/api/recycle-bin/restore", { kind, id }),
  settings: () => get<Settings>("/api/settings"),
  githubStatus: (signal?: AbortSignal) => get<GitHubStatus>("/api/github", signal),
  startGitHubSignIn: () => post<GitHubDeviceCode>("/api/github/device"),
  checkGitHubSignIn: (id: string, signal: AbortSignal) =>
    request<{ login?: string; retryIn?: number }>("POST", "/api/github/device/check", { id }, signal),
  cancelGitHubSignIn: (id: string) => post("/api/github/device/cancel", { id }),
  disconnectGitHub: () => request<GitHubStatus>("DELETE", "/api/github"),
  saveSettings: (model: string, concurrency: number, gradingAgent?: string) =>
    put<Settings>("/api/settings", gradingAgent ? { gradingAgent, model, concurrency } : { model, concurrency }),
  models: (agent: ChatAgent = "codex", signal?: AbortSignal) =>
    get<Model[]>(`/api/models?agent=${encodeURIComponent(agent)}`, signal),
  saveMCP: (enabled: boolean, port: number) => put<Settings>("/api/mcp", { enabled, port }),
  listDir: (path: string, hidden = false) =>
    get<DirListing>(`/api/fs?path=${encodeURIComponent(path)}${hidden ? "&hidden=1" : ""}`),

  classes: () => get<{ classes: ClassInfo[]; legacy: Homework[] }>("/api/classes"),
  createClass: (input: ClassInput) => post<ClassInfo>("/api/classes", input),
  updateClass: (id: number, input: ClassInput) => put<ClassInfo>(`/api/classes/${id}`, input),
  deleteClass: (id: number, confirmation: string) => request("DELETE", `/api/classes/${id}`, undefined, undefined, confirmation),
  importRoster: (id: number, path: string) => post<ClassInfo>(`/api/classes/${id}/roster`, { path }),
  previewRoster: (path: string) => post<RosterPreview>("/api/roster/preview", { path }),
  suggestClassName: (path: string) => post<{ name: string }>("/api/roster/suggest-name", { path }),
  classWorkspace: (id: number, signal?: AbortSignal) =>
    get<{ class: ClassInfo; homeworks: { homework: Homework; graded: number }[] }>(`/api/classes/${id}`, signal),
  classStudents: (id: number) => get<Student[]>(`/api/classes/${id}/students`),
  classReport: (id: number) => get<Report>(`/api/classes/${id}/report`),

  students: () => get<Student[]>("/api/students"),
  updateStudent: (original: Student, student: Student, classId?: number) =>
    put<Student>(`/api${classId === undefined ? "" : `/classes/${classId}`}/students/${encodeURIComponent(original.studentId)}`, { original, student }),
  removeClassStudent: (classId: number, student: Student, confirmation: string) =>
    request("POST", `/api/classes/${classId}/students/${encodeURIComponent(student.studentId)}/delete`, { name: student.name }, undefined, confirmation),
  studentImpact: (id: string) => get<{ classes: number; grades: number }>(`/api/students/${encodeURIComponent(id)}/impact`),
  deleteStudent: (id: string, impact: { classes: number; grades: number }, confirmation: string) =>
    request("POST", `/api/students/${encodeURIComponent(id)}/delete`, impact, undefined, confirmation),
  studentHistory: (id: string) =>
    get<{ homework: Homework; record: GradeRecord }[]>(`/api/students/${encodeURIComponent(id)}/history`),

  createHomework: (classId: number, homework: Partial<Homework>) =>
    post<Homework>(`/api/classes/${classId}/homeworks`, { homework }),
  importHomework: (classId: number, path: string) => post<Homework>(`/api/classes/${classId}/homeworks/import`, { path }),
  readHomeworkFile: (path: string) => post<Homework>("/api/homework-file", { path }),
  homework: (classId: number, id: string) => get<HomeworkSession>(hwPath(classId, id)),
  saveRubric: (classId: number, id: string, homework: Partial<Homework>, mode: "update" | "replace" | "copy", newId = "") =>
    put<Homework>(`${hwPath(classId, id)}/rubric`, { homework, mode, newId }),
  renameHomework: (classId: number, id: string, name: string) => put(`${hwPath(classId, id)}/name`, { name }),
  deleteHomework: (classId: number, id: string, confirmation: string) => request("DELETE", hwPath(classId, id), undefined, undefined, confirmation),
  setSource: (classId: number, id: string, path: string, reference: string, identifyGroups = false) =>
    post<{ needsMatch: boolean }>(`${hwPath(classId, id)}/source`, { path, reference, identifyGroups: identifyGroups || undefined }),
  confirmSource: (classId: number, id: string, matches: Record<string, number>) =>
    post(`${hwPath(classId, id)}/source/confirm`, { matches }),
  answerGradingQuestion: (classId: number, id: string, homeworkGeneration: number, index: number, issue: string, answer: string, questionId?: number) =>
    post(`${hwPath(classId, id)}/answer-group-question`, { homeworkGeneration, index, issue, answer, questionId }),
  renameGroup: (hw: Homework, homeworkGeneration: number, groupId: string, original: string, name: string) =>
    put(`${hwPath(hw.classId, hw.id)}/group-name`, { homeworkGeneration, groupId, original, name }),
  identifyGroups: (classId: number, id: string, homeworkGeneration: number, rowIds: string[]) =>
    post<{ queued: number }>(`${hwPath(classId, id)}/identify-groups`, { homeworkGeneration, rowIds }),
  grade: (classId: number, id: string, indices: number[], skipCompleted: boolean, regradeInstruction?: string) =>
    post<{ queued: number }>(`${hwPath(classId, id)}/grade`, { indices, skipCompleted, regradeInstruction }),
  cancel: (classId: number, id: string, indices: number[] = []) => post(`${hwPath(classId, id)}/cancel`, { indices }),
  setAdjustments: (hw: Homework, studentIds: string[], points: number, reason: string) =>
    post(`${hwPath(hw.classId, hw.id)}/adjustments`, { studentIds, points, reason }),
  saveScore: (classId: number, id: string, studentId: string, index: number, score: number) =>
    post(`${hwPath(classId, id)}/score`, { studentId, index, score }),
  saveAnnotation: (classId: number, id: string, body: {
    studentId: string; index: number; position: number; expected?: Annotation | null;
    annotation: Annotation | null; adjustScore: boolean;
  }, confirmation?: string) => request("POST", `${hwPath(classId, id)}/annotation`, body, undefined, confirmation),
  exportHomework: (classId: number, id: string, path: string, gradedOnly: boolean, overwrite = false) =>
    post<{ path: string }>(`${hwPath(classId, id)}/export`, { path, gradedOnly, overwrite }),

  exportChat: (messages: ChatMessage[], draft: ExportPlan | null, selection: ChatSelection) =>
    post<{ message: string; plan?: ExportPlan; report?: Report }>("/api/export/chat", { messages, draft, ...selection }),
  exportReport: (plan: ExportPlan) => post<Report>("/api/export/report", { plan }),
  writeReport: (plan: ExportPlan, path: string, overwrite = false) =>
    post<{ path: string }>("/api/export/write", { plan, path, overwrite }),
  prepareDownload: (plan: ExportPlan, name: string, format: "csv" | "xlsx", sheet?: number) =>
    post<{ url: string }>("/api/export/downloads", { plan, name, format, sheet }),
  savedExports: () => get<SavedExport[]>("/api/export/saved"),
  saveExport: (name: string, plan: ExportPlan) => post<SavedExport>("/api/export/saved", { name, plan }),
};

export type ChatEvent =
  | { type: "delta" | "reasoning" | "commentary"; text: string; itemId?: string }
  | { type: "tool"; text: string; itemId?: string; status?: "running" | "succeeded" | "failed" }
  | { type: "done"; text: string }
  | { type: "error"; error: string };

/** Streams a local agent chat turn as newline-delimited JSON events. */
export async function streamChat(messages: ChatMessage[], context: string, selection: ChatSelection, onEvent: (e: ChatEvent) => void, signal: AbortSignal,
  attachments: { name: string; data: string }[] = []) {
  const res = await fetch("/api/chat", {
    method: "POST",
    signal,
    headers: { "Content-Type": "application/json", "X-Grader-Generation": generation, "X-Grader-Session": await localSession() },
    body: JSON.stringify({ messages, context, ...selection, attachments }),
  });
  if (!res.ok || !res.body) {
    const data = await res.json().catch(() => null);
    throw new ApiError(data?.error || res.statusText, res.status);
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let nl: number;
    while ((nl = buffer.indexOf("\n")) >= 0) {
      const line = buffer.slice(0, nl).trim();
      buffer = buffer.slice(nl + 1);
      if (line) onEvent(JSON.parse(line));
    }
  }
}

export const errorText = (err: unknown) => (err instanceof Error ? err.message : String(err));
