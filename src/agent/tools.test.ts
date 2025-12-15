import { describe, test, expect, beforeEach } from "bun:test";
import { createInMemoryDb, type DB } from "../db";
import { executeGradeQuestion, type GradingContext } from "./tools";
import * as queries from "../db/queries";
import type { Homework } from "../schema";

// Test fixtures
const createTestHomework = (): Homework => ({
  id: "test-homework-1",
  title: "Test Homework",
  description: "A test homework for unit tests",
  totalPoints: 100,
  questions: [
    {
      title: "Question 1",
      description: "First question",
      totalPoints: 30,
    },
    {
      title: "Question 2",
      description: "Second question",
      totalPoints: 40,
    },
    {
      title: "Question 3",
      description: "Third question",
      totalPoints: 30,
    },
  ],
});

const createTestStudent = () => ({
  studentId: "student-1",
  name: "Test Student",
  gradePerQuestion: [],
  totalGrade: 0,
});

describe("executeGradeQuestion", () => {
  let db: DB;
  let homework: Homework;
  let gradingContext: GradingContext;

  beforeEach(() => {
    db = createInMemoryDb();

    homework = createTestHomework();
    const student = createTestStudent();

    // Setup homework and student in DB
    queries.upsertHomework(db, homework);
    queries.createQuestionsForStudent(db, homework, student);

    gradingContext = {
      db,
      studentId: student.studentId,
      questionIndex: 0,
      homeworkId: homework.id,
    };
  });

  test("should update grade in database with correct score and feedback", async () => {
    const result = await executeGradeQuestion(
      { index: 0, score: 25, feedback: "Good job!" },
      gradingContext,
      homework
    );

    // Verify DB was updated
    const grades = queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(25);
    expect(q1Grade?.gradedQuestion.feedback).toBe("Good job!");
    expect(result).toContain("Question 1 graded successfully");
    expect(result).toContain("25/30");
  });

  test("should set gradedAt timestamp when grading", async () => {
    // Use second-level precision since SQLite stores timestamps in seconds
    const beforeGrading = Math.floor(Date.now() / 1000) * 1000;

    await executeGradeQuestion(
      { index: 0, score: 20, feedback: "Nice work" },
      gradingContext,
      homework
    );

    const grades = queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.gradedAt).toBeDefined();
    expect(q1Grade?.gradedQuestion.gradedAt!.getTime()).toBeGreaterThanOrEqual(
      beforeGrading
    );
  });

  test("should throw error for invalid question index (negative)", async () => {
    await expect(
      executeGradeQuestion(
        { index: -1, score: 10, feedback: "test" },
        gradingContext,
        homework
      )
    ).rejects.toThrow("Invalid index: -1");
  });

  test("should throw error for invalid question index (out of bounds)", async () => {
    await expect(
      executeGradeQuestion(
        { index: 99, score: 10, feedback: "test" },
        gradingContext,
        homework
      )
    ).rejects.toThrow("Invalid index: 99");
  });

  test("should throw error when score exceeds max points", async () => {
    await expect(
      executeGradeQuestion(
        { index: 0, score: 50, feedback: "test" }, // max is 30
        gradingContext,
        homework
      )
    ).rejects.toThrow(
      "Score is greater than the total points available for the question: 50 > 30"
    );
  });

  test("should return success message with correct format", async () => {
    const result = await executeGradeQuestion(
      { index: 1, score: 35, feedback: "Well done" },
      gradingContext,
      homework
    );

    expect(result).toBe(
      "Question 2 graded successfully with score 35/40. Total graded questions: 1"
    );
  });

  test("should correctly count total graded questions", async () => {
    // Grade first question
    const result1 = await executeGradeQuestion(
      { index: 0, score: 25, feedback: "Q1 feedback" },
      gradingContext,
      homework
    );
    expect(result1).toContain("Total graded questions: 1");

    // Grade second question
    const result2 = await executeGradeQuestion(
      { index: 1, score: 35, feedback: "Q2 feedback" },
      gradingContext,
      homework
    );
    expect(result2).toContain("Total graded questions: 2");

    // Grade third question
    const result3 = await executeGradeQuestion(
      { index: 2, score: 28, feedback: "Q3 feedback" },
      gradingContext,
      homework
    );
    expect(result3).toContain("Total graded questions: 3");
  });

  test("should allow score of 0", async () => {
    const result = await executeGradeQuestion(
      { index: 0, score: 0, feedback: "No points earned" },
      gradingContext,
      homework
    );

    const grades = queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(0);
    expect(result).toContain("0/30");
  });

  test("should allow max score", async () => {
    const result = await executeGradeQuestion(
      { index: 0, score: 30, feedback: "Perfect!" },
      gradingContext,
      homework
    );

    const grades = queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(30);
    expect(result).toContain("30/30");
  });

  test("should allow updating a previously graded question", async () => {
    // Grade first time
    await executeGradeQuestion(
      { index: 0, score: 20, feedback: "Initial grade" },
      gradingContext,
      homework
    );

    // Re-grade (update)
    await executeGradeQuestion(
      { index: 0, score: 25, feedback: "Updated grade" },
      gradingContext,
      homework
    );

    const grades = queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(25);
    expect(q1Grade?.gradedQuestion.feedback).toBe("Updated grade");
  });
});

describe("countGradedQuestions", () => {
  let db: DB;
  let homework: Homework;
  let gradingContext: GradingContext;

  beforeEach(() => {
    db = createInMemoryDb();

    homework = createTestHomework();
    const student = createTestStudent();

    queries.upsertHomework(db, homework);
    queries.createQuestionsForStudent(db, homework, student);

    gradingContext = {
      db,
      studentId: student.studentId,
      questionIndex: 0,
      homeworkId: homework.id,
    };
  });

  test("should return 0 when no questions are graded", () => {
    const count = queries.countGradedQuestions(db, "student-1", homework.id);
    expect(count).toBe(0);
  });

  test("should count only questions with gradedAt set", async () => {
    // Grade one question
    await executeGradeQuestion(
      { index: 0, score: 25, feedback: "test" },
      gradingContext,
      homework
    );

    const count = queries.countGradedQuestions(db, "student-1", homework.id);
    expect(count).toBe(1);
  });

  test("should correctly count multiple graded questions", async () => {
    await executeGradeQuestion(
      { index: 0, score: 25, feedback: "test" },
      gradingContext,
      homework
    );
    await executeGradeQuestion(
      { index: 1, score: 35, feedback: "test" },
      gradingContext,
      homework
    );
    await executeGradeQuestion(
      { index: 2, score: 28, feedback: "test" },
      gradingContext,
      homework
    );

    const count = queries.countGradedQuestions(db, "student-1", homework.id);
    expect(count).toBe(3);
  });
});
