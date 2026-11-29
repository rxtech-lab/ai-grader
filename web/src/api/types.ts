export type Term = "Fall" | "Spring" | "Summer" | "Winter";
export const TERMS: Term[] = ["Fall", "Spring", "Summer", "Winter"];

export interface ClassInfo {
  id: number;
  name: string;
  size: number;
  courseNumber: string;
  term: Term | "";
  year: number;
  label: string;
  homeworks?: number;
}

export interface Question {
  title: string;
  description: string;
  options?: string[];
  answer?: string;
  questions?: Question[];
  totalPoints: number;
}

export interface Homework {
  id: string;
  title: string;
  description: string;
  questions: Question[];
  totalPoints: number;
  groupWork?: boolean;
  courseNumber?: string;
  term?: string;
  year?: number;
  name: string;
  displayTitle?: string;
  classId: number;
}

export interface Student {
  studentId: string;
  name: string;
  firstName?: string;
  lastName?: string;
  email?: string;
  displayId: string;
}

export interface Bounds {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

export interface Annotation {
  file: string;
  page: number;
  note?: string;
  part?: string;
  quote?: string;
  textStart?: number;
  bounds?: Bounds;
  deducted?: number;
}

export interface Grade {
  index: number;
  score: number;
  feedback: string;
  annotations?: Annotation[];
}

export interface Usage {
  model: string;
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheCreationTokens: number;
  totalCostUsd: number;
}

export interface GradeRecord {
  student: Student;
  grades: Grade[];
  feedback: string;
  usage: Usage;
  hasUsage: boolean;
  complete: boolean;
  groupKey?: string;
  groupFile?: string;
  memberEvidence?: string;
  raw: number;
  possible: number;
  final: number;
}

export interface SubmissionFile {
  id: number;
  name: string;
  kind: "pdf" | "image" | "document" | "text" | "other";
  key: string;
  submission: number;
}

export interface SubmissionAttempt {
  index: number;
  number: number;
  modifiedAt: number;
  late: boolean;
}

export interface Row {
  id: string;
  name: string;
  displayId: string;
  submission: number;
  queue: number;
  record: number;
  kind: "student" | "group" | "record" | "roster";
  late?: boolean;
}

export type JobStatus = "idle" | "queued" | "grading" | "canceling" | "done" | "error" | "canceled";

export interface LogLine {
  kind: "status" | "summary" | "message" | "question" | "mark" | "grade" | "deduction";
  text: string;
}

export interface Job {
  attemptId?: string;
  index: number;
  status: JobStatus;
  error?: string;
  log: LogLine[];
  grades: Grade[];
  drawings: Record<number, Annotation[]> | null;
  question: number | null;
  startedAt?: number;
  finishedAt?: number;
}

export interface MatchState {
  unresolved: Student[];
  members: Student[];
  matches: Record<string, number> | null;
}

export interface HomeworkSession {
  homework: Homework;
  class: ClassInfo | null;
  records: GradeRecord[];
  source: string;
  reference: string;
  prepared: boolean;
  generation: number;
  submissions: { index: number; student: Student; files: string[]; attempts: SubmissionAttempt[] }[];
  files: SubmissionFile[];
  rows: Row[];
  running: number;
  queued: number;
  concurrency: number;
  model: string;
  match: MatchState | null;
  notice: string;
  jobs?: Job[];
}

export interface Settings {
  model: string;
  concurrency: number;
  runCode: boolean;
  workspace: string;
  home: string;
  separator: string;
  chat: boolean;
  claudeChat: boolean;
  exportChat: boolean;
  claudeExportChat: boolean;
  mcp: { enabled: boolean; port: number; url: string; error?: string } | null;
}

export interface Model {
  id: string;
  name: string;
}

export interface DirEntry {
  name: string;
  path: string;
  dir: boolean;
  size: number;
  modTime: number;
}

export interface DirListing {
  path: string;
  parent: string;
  file: string;
  entries: DirEntry[];
}

export interface ExportPlan {
  classIds: number[];
  rosterOnly: boolean;
  homeworkIds: string[];
  normalize: { homeworkId: string; max: number }[];
}

export interface ReportRow {
  class: ClassInfo;
  student: Student;
  homework?: { id: string; rubricId: string; title: string; max: number };
  score: number | null;
  max: number;
  complete: boolean;
  virtual: boolean;
}

export interface Report {
  rosterOnly: boolean;
  rows: ReportRow[];
}

export interface SavedExport {
  id: number;
  name: string;
  plan: ExportPlan;
}

export interface ChatMessage {
  role: "user" | "assistant";
  text: string;
}

export type ChatAgent = "codex" | "claude";

export interface ChatSelection {
  agent: ChatAgent;
  model: string;
}

export interface RecycledItem {
  kind: "class" | "homework" | "student" | "annotation";
  id: string;
  name: string;
  parent?: string;
  deletedAt?: number;
}
