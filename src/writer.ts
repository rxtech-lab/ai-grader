/**
 * Database writer module - thin wrapper around Drizzle ORM queries
 *
 * This module provides backward-compatible exports for database operations
 * while using the new Drizzle-based implementation underneath.
 */

import { createDb, initializeDb, type DB } from "./db";
import * as queries from "./db/queries";
import type { Homework, Student } from "./schema";

// Re-export from db modules for direct access
export { createDb, initializeDb, createInMemoryDb, type DB } from "./db";
export * from "./db/queries";

// ============================================================================
// BACKWARD-COMPATIBLE FUNCTIONS
// ============================================================================

/**
 * Initialize the grades database with tables
 * @deprecated Use createDb() and initializeDb() instead for more control
 */
export const initializeGradesDb = (dbPath: string): DB => {
  const db = createDb(dbPath);
  initializeDb(db);
  return db;
};

/**
 * Save or update a student's grade (upsert)
 * This maintains the old API signature for backward compatibility
 */
export const saveGrade = (
  db: DB,
  student: Student,
  homework: Homework
): void => {
  // Upsert student
  queries.upsertStudent(db, student.studentId, student.name);

  // Ensure homework exists and get questions
  const homeworkQuestions = queries.getQuestionsByHomework(db, homework.id);

  // Update grades for each graded question
  for (const grade of student.gradePerQuestion) {
    const question = homeworkQuestions.find((q) => q.index === grade.index);
    if (question) {
      // Find or create the graded question
      let gradedQuestion = queries.getGradedQuestionByStudentAndQuestion(
        db,
        student.studentId,
        question.id
      );

      if (!gradedQuestion) {
        gradedQuestion = queries.createGradedQuestion(
          db,
          student.studentId,
          question.id,
          grade.score,
          grade.feedback
        );
      } else {
        queries.updateGradedQuestion(db, gradedQuestion.id, {
          score: grade.score,
          feedback: grade.feedback,
        });
      }
    }
  }
};

/**
 * Get all graded students from the database
 * Returns students with their grades for a specific homework
 */
export const getGradedStudents = (db: DB, homeworkId: string): Student[] => {
  const studentsWithGrades = queries.getStudentsWithGrades(db, homeworkId);
  const homework = queries.getHomework(db, homeworkId);

  if (!homework) {
    return [];
  }

  return studentsWithGrades.map((sw) => {
    const sumScores = sw.grades.reduce((sum, g) => sum + g.score, 0);
    const sumPossible = sw.grades.reduce((sum, g) => sum + g.possibleScore, 0);
    const totalGrade =
      sumPossible === 0
        ? 0
        : (sumScores / sumPossible) * homework.totalPoints;

    return {
      studentId: sw.student.studentId,
      name: sw.student.name,
      totalGrade,
      gradePerQuestion: sw.grades.map((g) => ({
        index: g.questionIndex,
        score: g.score,
        feedback: g.feedback ?? "",
      })),
    };
  });
};

/**
 * Initialize grading for a student - creates all graded questions with score=0
 */
export const initializeStudentGrading = (
  db: DB,
  homework: Homework,
  student: Student
): void => {
  queries.createQuestionsForStudent(db, homework, student);
};

/**
 * Update a single question grade
 */
export const updateQuestionGrade = (
  db: DB,
  studentId: string,
  homeworkId: string,
  questionIndex: number,
  score: number,
  feedback: string
): void => {
  queries.updateGrade(db, studentId, questionIndex, homeworkId, score, feedback);
};

/**
 * Get or create homework from spec
 */
export const ensureHomework = (db: DB, homework: Homework): void => {
  queries.upsertHomework(db, homework);
};

/**
 * Get homework spec from database
 */
export const getHomeworkSpec = (db: DB, homeworkId: string): Homework | null => {
  const hw = queries.getHomework(db, homeworkId);
  return hw?.spec ?? null;
};

/**
 * Calculate total score for a student
 */
export const calculateTotalScore = (
  db: DB,
  studentId: string,
  homeworkId: string
): number => {
  return queries.calculateStudentTotalScore(db, studentId, homeworkId);
};

/**
 * Get all students (regardless of grades)
 */
export const getAllStudentsFromDb = (db: DB): Array<{
  studentId: string;
  name: string;
}> => {
  return queries.getAllStudents(db);
};
