import {
  sqliteTable,
  text,
  integer,
  real,
  uniqueIndex,
} from "drizzle-orm/sqlite-core";
import { sql } from "drizzle-orm";
import type { Homework } from "../schema";

// Students table
export const students = sqliteTable("students", {
  studentId: text("student_id").primaryKey(),
  name: text("name").notNull(),
});

// Homeworks table - stores full spec as JSON
export const homeworks = sqliteTable("homeworks", {
  id: text("id").primaryKey(),
  title: text("title").notNull(),
  description: text("description").notNull(),
  totalPoints: real("total_points").notNull(),
  spec: text("spec", { mode: "json" }).notNull().$type<Homework>(),
  createdAt: integer("created_at", { mode: "timestamp" })
    .notNull()
    .default(sql`(unixepoch())`),
});

export const homeworkFeedback = sqliteTable(
  "homework_feedback",
  {
    id: integer("id").primaryKey({ autoIncrement: true }),
    homeworkId: text("homework_id")
      .notNull()
      .references(() => homeworks.id, { onDelete: "cascade" }),
    studentId: text("student_id")
      .notNull()
      .references(() => students.studentId, { onDelete: "cascade" }),
    feedback: text("feedback").notNull(),
    createdAt: integer("created_at", { mode: "timestamp" })
      .notNull()
      .default(sql`(unixepoch())`),
  },
  (table) => [
    uniqueIndex("homework_feedback_student_homework").on(
      table.studentId,
      table.homeworkId
    ),
  ]
);

// Questions table - TOP-LEVEL ONLY from homework spec
export const questions = sqliteTable(
  "questions",
  {
    id: integer("id").primaryKey({ autoIncrement: true }),
    homeworkId: text("homework_id")
      .notNull()
      .references(() => homeworks.id, { onDelete: "cascade" }),
    index: integer("index").notNull(), // Top-level question index (0, 1, 2...)
    title: text("title").notNull(),
    possibleScore: real("possible_score").notNull(), // totalPoints from spec
  },
  (table) => [
    uniqueIndex("questions_homework_index").on(table.homeworkId, table.index),
  ]
);

// Graded questions table - student grades per question
export const gradedQuestions = sqliteTable(
  "graded_questions",
  {
    id: integer("id").primaryKey({ autoIncrement: true }),
    studentId: text("student_id")
      .notNull()
      .references(() => students.studentId, { onDelete: "cascade" }),
    questionId: integer("question_id")
      .notNull()
      .references(() => questions.id, { onDelete: "cascade" }),
    score: real("score").notNull().default(0), // Initial score is 0
    feedback: text("feedback").default(""),
    gradedAt: integer("graded_at", { mode: "timestamp" }), // Set when question is graded
  },
  (table) => [
    uniqueIndex("graded_questions_student_question").on(
      table.studentId,
      table.questionId
    ),
  ]
);

// Contracts table - for Solidity testing
export const contracts = sqliteTable("contracts", {
  id: integer("id").primaryKey({ autoIncrement: true }),
  gradedQuestionId: integer("graded_question_id")
    .notNull()
    .references(() => gradedQuestions.id, { onDelete: "cascade" }),
  address: text("address").notNull(),
  abi: text("abi").notNull(), // Store ABI as JSON string
  deployedAt: integer("deployed_at", { mode: "timestamp" })
    .notNull()
    .default(sql`(unixepoch())`),
});

// Usage table - tracks API usage per student per homework
export const usage = sqliteTable(
  "usage",
  {
    id: integer("id").primaryKey({ autoIncrement: true }),
    homeworkId: text("homework_id")
      .notNull()
      .references(() => homeworks.id, { onDelete: "cascade" }),
    studentId: text("student_id")
      .notNull()
      .references(() => students.studentId, { onDelete: "cascade" }),
    inputTokens: integer("input_tokens").notNull().default(0),
    outputTokens: integer("output_tokens").notNull().default(0),
    cacheReadTokens: integer("cache_read_tokens").notNull().default(0),
    cacheCreationTokens: integer("cache_creation_tokens").notNull().default(0),
    totalCostUsd: real("total_cost_usd").notNull().default(0),
    model: text("model").notNull().default(""),
    createdAt: integer("created_at", { mode: "timestamp" })
      .notNull()
      .default(sql`(unixepoch())`),
  },
  (table) => [
    uniqueIndex("usage_student_homework").on(table.studentId, table.homeworkId),
  ]
);

// Type exports for TypeScript inference
export type Student = typeof students.$inferSelect;
export type NewStudent = typeof students.$inferInsert;

export type HomeworkRecord = typeof homeworks.$inferSelect;
export type NewHomework = typeof homeworks.$inferInsert;

export type Question = typeof questions.$inferSelect;
export type NewQuestion = typeof questions.$inferInsert;

export type GradedQuestion = typeof gradedQuestions.$inferSelect;
export type NewGradedQuestion = typeof gradedQuestions.$inferInsert;

export type Contract = typeof contracts.$inferSelect;
export type NewContract = typeof contracts.$inferInsert;

export type Usage = typeof usage.$inferSelect;
export type NewUsage = typeof usage.$inferInsert;
