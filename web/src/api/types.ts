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
  adjustment: number;
  adjustmentReason?: string;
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
  label?: string;
  index: number;
  number: number;
  modifiedAt: number;
  late: boolean;
}

export interface Row {
  reviewAttempts?: SubmissionAttempt[];
  rosterStudent?: Student;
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
  kind: "status" | "tool" | "summary" | "message" | "question" | "mark" | "grade" | "deduction";
  text: string;
  /** Tool lines only. */
  status?: "running" | "succeeded" | "failed" | "canceled";
}

export interface Job {
  issue?: string;
  questionId?: number;
  questionOptions?: string[];
  multiSelect?: boolean;
  attemptId?: string;
  identifyOnly?: boolean;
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

export interface SubmissionGroup {
  id: string;
  name: string;
  file: string;
  queue: number;
  rowIds: string[];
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
  groups?: SubmissionGroup[];
  groupRoster?: Pick<Student, "name" | "studentId">[];
  running: number;
  queued: number;
  concurrency: number;
  model: string;
  match: MatchState | null;
  notice: string;
  jobs?: Job[];
}

export interface ACPAuthMethod {
  id: string;
  name: string;
  description?: string;
  kind?: "oauth" | "api_key" | "terminal" | "adc" | "agent" | string;
  envVar?: string;
}

export interface ACPClientSummary {
  id: string;
  agentKey: string;
  name: string;
  firstClass?: boolean;
  version?: string;
  authenticated?: boolean;
}

export interface ACPClientInfo {
  id: string;
  agentKey: string;
  name: string;
  description: string;
  repository?: string;
  website?: string;
  icon?: string;
  firstClass: boolean;
  featured: boolean;
  installed: boolean;
  installable: boolean;
  installMethod?: string;
  installedVersion?: string;
  latestVersion?: string;
  updateAvailable: boolean;
  canUpdate: boolean;
  canUninstall: boolean;
  binaryPath?: string;
  authenticated?: boolean;
  authStatus?: string;
  authDetail?: string;
  authMethods?: ACPAuthMethod[];
  detail?: string;
}

export interface ACPClientsSnapshot {
  registryError?: string;
  clients: ACPClientInfo[];
}

export interface AgentRuntimeStatus {
  id: string;
  name: string;
  kind: "codex" | "claude" | "acp";
  firstClass?: boolean;
  installed: boolean;
  binary?: string;
  version?: string;
  latestVersion?: string;
  updateAvailable: boolean;
  installMethod?: string;
  canInstall: boolean;
  canUpdate: boolean;
  authenticated?: boolean;
  authDetail?: string;
  detail?: string;
}

export interface RuntimeUpdateResult {
  runtime: AgentRuntimeStatus;
  message: string;
  output?: string;
}

export interface Settings {
  gradingAgent: string;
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
  acpClients: ACPClientSummary[];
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

/** One worksheet: what it selects and how its rows and columns are laid out. */
export interface ExportSheet {
  name?: string;
  classIds: number[];
  rosterOnly: boolean;
  homeworkIds: string[];
  normalize: { homeworkId: string; max: number }[];
  filters?: { field: string; op: string; value: string }[];
  matchAny?: boolean;
  rows?: "entries" | "students" | "";
  columns?: { field: string; label?: string }[];
  sort?: { field: string; desc?: boolean }[];
  limit?: number;
}

/** The first worksheet, plus any further sheets of the Excel workbook. */
export interface ExportPlan extends ExportSheet {
  sheets?: ExportSheet[];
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

/** A worksheet laid out as written to files. */
export interface ReportSheet {
  name: string;
  rosterOnly: boolean;
  custom: boolean;
  columns: string[];
  cells: (string | number)[][];
  rows: ReportRow[];
}

export interface Report {
  rosterOnly: boolean;
  rows: ReportRow[];
  sheets?: ReportSheet[];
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

export type ChatAgent = string;

export interface ChatSelection {
  agent: ChatAgent;
  model: string;
}

export interface RecycledItem {
  kind: "class" | "homework" | "enrollment" | "student" | "submission" | "annotation";
  id: string;
  name: string;
  parent?: string;
  deletedAt?: number;
}
