import type { DB } from "../../db";
import {
  getHomework,
  getQuestionsByHomework,
  getStudentsWithGrades,
  isAllQuestionsGraded,
} from "../../db/queries";
import type { ExportRow, ExportMetadata, ExportScope } from "./types";

export interface PreparedExportData {
  rows: ExportRow[];
  metadata: ExportMetadata;
}

/**
 * Prepare export data from database
 * @param db - Database connection
 * @param homeworkId - ID of the homework to export
 * @param scope - "graded_only" to include only fully graded students, "all_students" to include all
 */
export function prepareExportData(
  db: DB,
  homeworkId: string,
  scope: ExportScope
): PreparedExportData {
  const homework = getHomework(db, homeworkId);
  if (!homework) {
    throw new Error(`Homework not found: ${homeworkId}`);
  }

  const questions = getQuestionsByHomework(db, homeworkId);
  const studentsWithGrades = getStudentsWithGrades(db, homeworkId);

  const rows: ExportRow[] = [];

  for (const sw of studentsWithGrades) {
    // Filter based on scope
    if (scope === "graded_only") {
      const isFullyGraded = isAllQuestionsGraded(
        db,
        sw.student.studentId,
        homeworkId
      );
      if (!isFullyGraded) continue;
    }

    const questionScores: Record<string, number> = {};
    const questionMaxScores: Record<string, number> = {};
    let totalScore = 0;
    let totalPossible = 0;

    for (const q of questions) {
      const grade = sw.grades.find((g) => g.questionIndex === q.index);
      const key = `Q${q.index + 1}`;
      questionScores[key] = grade?.score ?? 0;
      questionMaxScores[key] = q.possibleScore;
      totalScore += grade?.score ?? 0;
      totalPossible += q.possibleScore;
    }

    const finalScore =
      totalPossible > 0
        ? (totalScore / totalPossible) * homework.totalPoints
        : 0;

    rows.push({
      studentId: sw.student.studentId,
      studentName: sw.student.name,
      questionScores,
      questionMaxScores,
      totalScore,
      totalPossibleScore: totalPossible,
      finalScore: Math.round(finalScore * 100) / 100, // Round to 2 decimal places
    });
  }

  // Sort by student name
  rows.sort((a, b) => a.studentName.localeCompare(b.studentName));

  return {
    rows,
    metadata: {
      homeworkId: homework.id,
      homeworkTitle: homework.title,
      homeworkTotalPoints: homework.totalPoints,
      exportedAt: new Date(),
      questionCount: questions.length,
      studentCount: rows.length,
    },
  };
}

/**
 * Get counts for display in scope selection
 */
export function getExportCounts(
  db: DB,
  homeworkId: string
): { gradedCount: number; totalCount: number } {
  const studentsWithGrades = getStudentsWithGrades(db, homeworkId);

  let gradedCount = 0;
  for (const sw of studentsWithGrades) {
    if (isAllQuestionsGraded(db, sw.student.studentId, homeworkId)) {
      gradedCount++;
    }
  }

  return {
    gradedCount,
    totalCount: studentsWithGrades.length,
  };
}
