import type { ExportRow, ExportMetadata } from "./types";

/**
 * Abstract base class for exporters
 */
export abstract class Exporter {
  protected rows: ExportRow[];
  protected metadata: ExportMetadata;

  constructor(rows: ExportRow[], metadata: ExportMetadata) {
    this.rows = rows;
    this.metadata = metadata;
  }

  /**
   * Export data to file
   * @param filePath - Path to write the file
   * @returns Promise resolving to the written file path
   */
  abstract export(filePath: string): Promise<string>;

  /**
   * Get file extension for this exporter
   */
  abstract getExtension(): string;

  /**
   * Get suggested filename based on homework title and date
   */
  getSuggestedFilename(): string {
    const sanitizedTitle = this.metadata.homeworkTitle
      .replace(/[^a-zA-Z0-9]/g, "_")
      .toLowerCase();
    const timestamp = new Date().toISOString().split("T")[0];
    return `${sanitizedTitle}_grades_${timestamp}.${this.getExtension()}`;
  }

  /**
   * Build column headers dynamically based on questions
   */
  protected getHeaders(): string[] {
    const baseHeaders = ["Student ID", "Student Name"];

    // Add question score columns
    const questionHeaders: string[] = [];
    const firstRow = this.rows[0];
    if (firstRow) {
      const keys = Object.keys(firstRow.questionScores).sort((a, b) => {
        // Sort Q1, Q2, Q3... numerically
        const numA = parseInt(a.replace("Q", ""), 10);
        const numB = parseInt(b.replace("Q", ""), 10);
        return numA - numB;
      });
      for (const key of keys) {
        questionHeaders.push(`${key} Score`);
        questionHeaders.push(`${key} Max`);
      }
    }

    return [
      ...baseHeaders,
      ...questionHeaders,
      "Total Score",
      "Total Possible",
      "Final Score",
    ];
  }

  /**
   * Get sorted question keys from a row
   */
  protected getSortedQuestionKeys(row: ExportRow): string[] {
    return Object.keys(row.questionScores).sort((a, b) => {
      const numA = parseInt(a.replace("Q", ""), 10);
      const numB = parseInt(b.replace("Q", ""), 10);
      return numA - numB;
    });
  }

  /**
   * Convert row to array of values matching headers
   */
  protected rowToValues(row: ExportRow): (string | number)[] {
    const values: (string | number)[] = [row.studentId, row.studentName];

    // Add question scores in order
    const keys = this.getSortedQuestionKeys(row);
    for (const key of keys) {
      values.push(row.questionScores[key] ?? 0);
      values.push(row.questionMaxScores[key] ?? 0);
    }

    values.push(row.totalScore);
    values.push(row.totalPossibleScore);
    values.push(Math.round(row.finalScore * 100) / 100); // Round to 2 decimal places

    return values;
  }
}
