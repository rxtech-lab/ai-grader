import { drizzle } from "drizzle-orm/bun-sqlite";
import { Database } from "bun:sqlite";
import { sql } from "drizzle-orm";
import * as schema from "./schema";

export type DB = ReturnType<typeof createDb>;

/**
 * Create a Drizzle database instance
 */
export function createDb(dbPath: string) {
  const sqlite = new Database(dbPath, { create: true });
  // Enable foreign keys
  sqlite.exec("PRAGMA foreign_keys = ON;");
  return drizzle(sqlite, { schema });
}

/**
 * Create an in-memory database (useful for testing)
 */
export function createInMemoryDb() {
  const sqlite = new Database(":memory:");
  sqlite.exec("PRAGMA foreign_keys = ON;");
  return drizzle(sqlite, { schema });
}

/**
 * Initialize the database by creating all tables
 */
export function initializeDb(db: DB): void {
  // Create students table
  db.run(sql`
    CREATE TABLE IF NOT EXISTS students (
      student_id TEXT PRIMARY KEY,
      name TEXT NOT NULL
    )
  `);

  // Create homeworks table
  db.run(sql`
    CREATE TABLE IF NOT EXISTS homeworks (
      id TEXT PRIMARY KEY,
      title TEXT NOT NULL,
      description TEXT NOT NULL,
      total_points REAL NOT NULL,
      spec TEXT NOT NULL,
      created_at INTEGER NOT NULL DEFAULT (unixepoch())
    )
  `);

  // Create homework_feedback table
  db.run(sql`
    CREATE TABLE IF NOT EXISTS homework_feedback (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      homework_id TEXT NOT NULL REFERENCES homeworks(id) ON DELETE CASCADE,
      student_id TEXT NOT NULL REFERENCES students(student_id) ON DELETE CASCADE,
      feedback TEXT NOT NULL,
      created_at INTEGER NOT NULL DEFAULT (unixepoch()),
      UNIQUE(student_id, homework_id)
    )
  `);

  // Create questions table
  db.run(sql`
    CREATE TABLE IF NOT EXISTS questions (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      homework_id TEXT NOT NULL REFERENCES homeworks(id) ON DELETE CASCADE,
      "index" INTEGER NOT NULL,
      title TEXT NOT NULL,
      possible_score REAL NOT NULL,
      UNIQUE(homework_id, "index")
    )
  `);

  // Create graded_questions table
  db.run(sql`
    CREATE TABLE IF NOT EXISTS graded_questions (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      student_id TEXT NOT NULL REFERENCES students(student_id) ON DELETE CASCADE,
      question_id INTEGER NOT NULL REFERENCES questions(id) ON DELETE CASCADE,
      score REAL NOT NULL DEFAULT 0,
      feedback TEXT DEFAULT '',
      UNIQUE(student_id, question_id)
    )
  `);

  // Create contracts table
  db.run(sql`
    CREATE TABLE IF NOT EXISTS contracts (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      graded_question_id INTEGER NOT NULL REFERENCES graded_questions(id) ON DELETE CASCADE,
      address TEXT NOT NULL,
      abi TEXT NOT NULL,
      deployed_at INTEGER NOT NULL DEFAULT (unixepoch())
    )
  `);

  // Create indexes
  db.run(sql`
    CREATE INDEX IF NOT EXISTS idx_questions_homework_id ON questions(homework_id)
  `);
  db.run(sql`
    CREATE INDEX IF NOT EXISTS idx_graded_questions_student_id ON graded_questions(student_id)
  `);
  db.run(sql`
    CREATE INDEX IF NOT EXISTS idx_graded_questions_question_id ON graded_questions(question_id)
  `);
  db.run(sql`
    CREATE INDEX IF NOT EXISTS idx_contracts_graded_question_id ON contracts(graded_question_id)
  `);
  db.run(sql`
    CREATE INDEX IF NOT EXISTS idx_homework_feedback_homework_id ON homework_feedback(homework_id)
  `);
  db.run(sql`
    CREATE INDEX IF NOT EXISTS idx_homework_feedback_student_id ON homework_feedback(student_id)
  `);
}

// Re-export schema
export * from "./schema";
