/**
 * Export data types for the grader export feature
 */

/**
 * A single row in the export file
 */
export interface ExportRow {
  studentId: string;
  studentName: string;
  /** Score per question, keyed by question label (e.g., "Q1", "Q2") */
  questionScores: Record<string, number>;
  /** Max possible score per question, keyed by question label */
  questionMaxScores: Record<string, number>;
  /** Sum of all question scores */
  totalScore: number;
  /** Sum of all max possible scores */
  totalPossibleScore: number;
  /** Final calculated score: (totalScore / totalPossibleScore) * homework.totalPoints */
  finalScore: number;
}

/**
 * Metadata about the export
 */
export interface ExportMetadata {
  homeworkId: string;
  homeworkTitle: string;
  homeworkTotalPoints: number;
  exportedAt: Date;
  questionCount: number;
  studentCount: number;
}

/**
 * Export scope options
 */
export type ExportScope = "graded_only" | "all_students";

/**
 * Export format options
 */
export type ExportFormat = "csv" | "excel";
