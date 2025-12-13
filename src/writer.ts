import { Database } from "bun:sqlite";
import type { Student, Question } from "./schema";

/**
 * Initialize the grades database with tables
 */
export const initializeGradesDb = (dbPath: string): void => {
  const db = new Database(dbPath, { create: true });

  db.run(`
    CREATE TABLE IF NOT EXISTS students (
      student_id TEXT PRIMARY KEY,
      name TEXT NOT NULL,
      total_grade REAL NOT NULL
    )
  `);

  db.run(`
    CREATE TABLE IF NOT EXISTS grades (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      student_id TEXT NOT NULL,
      question_index INTEGER NOT NULL,
      score REAL,
      feedback TEXT,
      FOREIGN KEY (student_id) REFERENCES students(student_id),
      UNIQUE(student_id, question_index)
    )
  `);

  db.close();
};

/**
 * Save or update a student's grade (upsert)
 */
export const saveGrade = (
  student: Student,
  questions: Question[],
  dbPath: string
): void => {
  const db = new Database(dbPath);

  // Upsert student
  db.run(
    `
    INSERT INTO students (student_id, name, total_grade)
    VALUES (?, ?, ?)
    ON CONFLICT(student_id) DO UPDATE SET
      name = excluded.name,
      total_grade = excluded.total_grade
  `,
    [student.studentId, student.name, student.totalGrade]
  );

  // Upsert grades for each question
  const upsertGrade = db.prepare(`
    INSERT INTO grades (student_id, question_index, score, feedback)
    VALUES (?, ?, ?, ?)
    ON CONFLICT(student_id, question_index) DO UPDATE SET
      score = excluded.score,
      feedback = excluded.feedback
  `);

  for (let i = 0; i < questions.length; i++) {
    const grade = student.gradePerQuestion.find((g) => g.index === i);
    upsertGrade.run(
      student.studentId,
      i,
      grade?.score ?? null,
      grade?.feedback ?? null
    );
  }

  db.close();
};

/**
 * Get all graded students from the database
 */
export const getGradedStudents = (dbPath: string): Student[] => {
  const db = new Database(dbPath);

  const students = db
    .query<
      { student_id: string; name: string; total_grade: number },
      []
    >("SELECT student_id, name, total_grade FROM students ORDER BY name")
    .all();

  const result: Student[] = students.map((s) => {
    const grades = db
      .query<
        { question_index: number; score: number | null; feedback: string | null },
        [string]
      >(
        "SELECT question_index, score, feedback FROM grades WHERE student_id = ? ORDER BY question_index"
      )
      .all(s.student_id);

    return {
      studentId: s.student_id,
      name: s.name,
      totalGrade: s.total_grade,
      gradePerQuestion: grades.map((g) => ({
        index: g.question_index,
        score: g.score ?? 0,
        feedback: g.feedback ?? "",
      })),
    };
  });

  db.close();
  return result;
};
