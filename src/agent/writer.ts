/**
 * Database writer module - thin wrapper around Drizzle ORM queries
 *
 * This module provides backward-compatible exports for database operations
 * while using the new Drizzle-based implementation underneath.
 */

import type { DB } from "../db";
import * as queries from "../db/queries";
import type { Homework, Student } from "../schema";

// Re-export from db modules for direct access
export { getDb, DB_PATH, createInMemoryDb, type DB } from "../db";
export * from "../db/queries";

/**
 * Save or update a student's grade (upsert)
 * This maintains the old API signature for backward compatibility
 */
export const saveGrade = async (
  db: DB,
  student: Student,
  homework: Homework
): Promise<void> => {
  // Upsert student
  await queries.upsertStudent(db, student.studentId, student.name);

  // Ensure homework exists and get questions
  const homeworkQuestions = await queries.getQuestionsByHomework(db, homework.id);

  // Update grades for each graded question
  for (const grade of student.gradePerQuestion) {
    const question = homeworkQuestions.find((q) => q.index === grade.index);
    if (question) {
      // Find or create the graded question
      let gradedQuestion = await queries.getGradedQuestionByStudentAndQuestion(
        db,
        student.studentId,
        question.id
      );

      if (!gradedQuestion) {
        gradedQuestion = await queries.createGradedQuestion(
          db,
          student.studentId,
          question.id,
          grade.score,
          grade.feedback
        );
      } else {
        await queries.updateGradedQuestion(db, gradedQuestion.id, {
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
export const getGradedStudents = async (db: DB, homeworkId: string): Promise<Student[]> => {
  const studentsWithGrades = await queries.getStudentsWithGrades(db, homeworkId);
  const homework = await queries.getHomework(db, homeworkId);

  if (!homework) {
    return [];
  }

  return studentsWithGrades.map((sw) => {
    const sumScores = sw.grades.reduce((sum, g) => sum + g.score, 0);
    const sumPossible = sw.grades.reduce((sum, g) => sum + g.possibleScore, 0);
    const totalGrade =
      sumPossible === 0 ? 0 : (sumScores / sumPossible) * homework.totalPoints;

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
export const initializeStudentGrading = async (
  db: DB,
  homework: Homework,
  student: Student
): Promise<void> => {
  await queries.createQuestionsForStudent(db, homework, student);
};

/**
 * Update a single question grade
 */
export const updateQuestionGrade = async (
  db: DB,
  studentId: string,
  homeworkId: string,
  questionIndex: number,
  score: number,
  feedback: string
): Promise<void> => {
  await queries.updateGrade(
    db,
    studentId,
    questionIndex,
    homeworkId,
    score,
    feedback
  );
};

/**
 * Get or create homework from spec
 */
export const ensureHomework = async (db: DB, homework: Homework): Promise<void> => {
  await queries.upsertHomework(db, homework);
};

/**
 * Get homework spec from database
 */
export const getHomeworkSpec = async (
  db: DB,
  homeworkId: string
): Promise<Homework | null> => {
  const hw = await queries.getHomework(db, homeworkId);
  return hw?.spec ?? null;
};

/**
 * Calculate total score for a student
 */
export const calculateTotalScore = async (
  db: DB,
  studentId: string,
  homeworkId: string
): Promise<number> => {
  return queries.calculateStudentTotalScore(db, studentId, homeworkId);
};

/**
 * Get all students (regardless of grades)
 */
export const getAllStudentsFromDb = async (
  db: DB
): Promise<Array<{
  studentId: string;
  name: string;
}>> => {
  return queries.getAllStudents(db);
};
