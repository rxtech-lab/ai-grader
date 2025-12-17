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

  beforeEach(async () => {
    db = createInMemoryDb() as any as DB;

    homework = createTestHomework();
    const student = createTestStudent();

    // Setup homework and student in DB
    await queries.upsertHomework(db, homework);
    await queries.createQuestionsForStudent(db, homework, student);

    gradingContext = {
      db,
      studentId: student.studentId,
      questionIndex: 0,
      homeworkId: homework.id,
    };
  });

  test("should update grade in database with correct score and feedback", async () => {
    const result = await executeGradeQuestion(
      { index: 0, score: 25, feedback: "Good job!", action: "replace" },
      gradingContext,
      homework
    );

    // Verify DB was updated
    const grades = await queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(25);
    expect(q1Grade?.gradedQuestion.feedback).toBe("Good job!");
    expect(result).toContain("Question 0 graded successfully");
    expect(result).toContain("25/30");
  });

  test("should set gradedAt timestamp when grading", async () => {
    // Use second-level precision since SQLite stores timestamps in seconds
    const beforeGrading = Math.floor(Date.now() / 1000) * 1000;

    await executeGradeQuestion(
      { index: 0, score: 20, feedback: "Nice work", action: "replace" },
      gradingContext,
      homework
    );

    const grades = await queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.gradedAt).toBeDefined();
    expect(q1Grade?.gradedQuestion.gradedAt!.getTime()).toBeGreaterThanOrEqual(
      beforeGrading
    );
  });

  test("should throw error for invalid question index (negative)", async () => {
    await expect(
      executeGradeQuestion(
        { index: -1, score: 10, feedback: "test", action: "replace" },
        gradingContext,
        homework
      )
    ).rejects.toThrow("Invalid index: -1");
  });

  test("should throw error for invalid question index (out of bounds)", async () => {
    await expect(
      executeGradeQuestion(
        { index: 99, score: 10, feedback: "test", action: "replace" },
        gradingContext,
        homework
      )
    ).rejects.toThrow("Invalid index: 99");
  });

  test("should throw error when score exceeds max points", async () => {
    await expect(
      executeGradeQuestion(
        { index: 0, score: 50, feedback: "test", action: "replace" }, // max is 30
        gradingContext,
        homework
      )
    ).rejects.toThrow(
      "Score is greater than the total points available for the question: 50 > 30"
    );
  });

  test("should return success message with correct format", async () => {
    const result = await executeGradeQuestion(
      { index: 1, score: 35, feedback: "Well done", action: "replace" },
      gradingContext,
      homework
    );

    expect(result).toBe(
      "Question 1 graded successfully with score 35/40. Total graded questions: 1"
    );
  });

  test("should correctly count total graded questions", async () => {
    // Grade first question
    const result1 = await executeGradeQuestion(
      { index: 0, score: 25, feedback: "Q1 feedback", action: "replace" },
      gradingContext,
      homework
    );
    expect(result1).toContain("Total graded questions: 1");

    // Grade second question
    const result2 = await executeGradeQuestion(
      { index: 1, score: 35, feedback: "Q2 feedback", action: "replace" },
      gradingContext,
      homework
    );
    expect(result2).toContain("Total graded questions: 2");

    // Grade third question
    const result3 = await executeGradeQuestion(
      { index: 2, score: 28, feedback: "Q3 feedback", action: "replace" },
      gradingContext,
      homework
    );
    expect(result3).toContain("Total graded questions: 3");
  });

  test("should allow score of 0", async () => {
    const result = await executeGradeQuestion(
      { index: 0, score: 0, feedback: "No points earned", action: "replace" },
      gradingContext,
      homework
    );

    const grades = await queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(0);
    expect(result).toContain("0/30");
  });

  test("should allow max score", async () => {
    const result = await executeGradeQuestion(
      { index: 0, score: 30, feedback: "Perfect!", action: "replace" },
      gradingContext,
      homework
    );

    const grades = await queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(30);
    expect(result).toContain("30/30");
  });

  test("should allow updating a previously graded question", async () => {
    // Grade first time
    await executeGradeQuestion(
      { index: 0, score: 20, feedback: "Initial grade", action: "replace" },
      gradingContext,
      homework
    );

    // Re-grade (update)
    await executeGradeQuestion(
      { index: 0, score: 25, feedback: "Updated grade", action: "replace" },
      gradingContext,
      homework
    );

    const grades = await queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(25);
    expect(q1Grade?.gradedQuestion.feedback).toBe("Updated grade");
  });

  // ============================================================================
  // ACTION TESTS: append, replace, deduct
  // ============================================================================

  describe("action: replace", () => {
    test("should replace score with new value", async () => {
      // First grade with replace
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      let grades = await queries.getStudentGrades(db, "student-1", homework.id);
      let q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(10);

      // Replace with new score
      await executeGradeQuestion(
        { index: 0, score: 25, feedback: "Replaced", action: "replace" },
        gradingContext,
        homework
      );

      grades = await queries.getStudentGrades(db, "student-1", homework.id);
      q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(25);
    });

    test("should replace with zero", async () => {
      await executeGradeQuestion(
        { index: 0, score: 20, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 0, feedback: "Reset to zero", action: "replace" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(0);
    });
  });

  describe("action: append", () => {
    test("should add score to current score", async () => {
      // Initial replace to set baseline
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      // Append 5 more points
      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Added 5 points", action: "append" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(15); // 10 + 5
    });

    test("should append multiple times", async () => {
      // Start with 0 (default) and append multiple times
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Part 1", action: "append" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 8, feedback: "Part 2", action: "append" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Part 3", action: "append" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(23); // 10 + 8 + 5
    });

    test("should throw error when append exceeds max points", async () => {
      await executeGradeQuestion(
        { index: 0, score: 25, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      // Try to append 10 more (total would be 35, max is 30)
      await expect(
        executeGradeQuestion(
          { index: 0, score: 10, feedback: "Too much", action: "append" },
          gradingContext,
          homework
        )
      ).rejects.toThrow("Score is greater than the total points available");
    });

    test("should append zero without changing score", async () => {
      await executeGradeQuestion(
        { index: 0, score: 15, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 0, feedback: "No change", action: "append" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(15);
    });
  });

  describe("action: deduct", () => {
    test("should subtract score from current score", async () => {
      // Set initial score
      await executeGradeQuestion(
        { index: 0, score: 25, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      // Deduct 5 points
      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Deducted for error", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(20); // 25 - 5
    });

    test("should allow multiple deductions", async () => {
      await executeGradeQuestion(
        { index: 0, score: 30, feedback: "Full score", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Error 1", action: "deduct" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 3, feedback: "Error 2", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(22); // 30 - 5 - 3
    });

    test("should allow deduction to zero", async () => {
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "All deducted", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(0);
    });

    test("should allow deduction resulting in negative score", async () => {
      // Note: The function doesn't prevent negative scores from deductions
      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Heavy penalty", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(-5); // 5 - 10
    });

    test("should deduct zero without changing score", async () => {
      await executeGradeQuestion(
        { index: 0, score: 20, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 0, feedback: "No deduction", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(20);
    });
  });

  describe("mixed actions", () => {
    test("should handle replace, append, and deduct in sequence", async () => {
      // Replace with 10
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      // Append 8
      await executeGradeQuestion(
        { index: 0, score: 8, feedback: "Bonus", action: "append" },
        gradingContext,
        homework
      );

      // Deduct 3
      await executeGradeQuestion(
        { index: 0, score: 3, feedback: "Penalty", action: "deduct" },
        gradingContext,
        homework
      );

      // Replace with 20
      await executeGradeQuestion(
        { index: 0, score: 20, feedback: "Regraded", action: "replace" },
        gradingContext,
        homework
      );

      // Append 5
      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Final bonus", action: "append" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(25); // 20 + 5
    });

    test("should grade different questions with different actions", async () => {
      // Question 0: append style
      await executeGradeQuestion(
        { index: 0, score: 15, feedback: "Q1 part 1", action: "append" },
        gradingContext,
        homework
      );
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Q1 part 2", action: "append" },
        gradingContext,
        homework
      );

      // Question 1: replace style
      await executeGradeQuestion(
        { index: 1, score: 35, feedback: "Q2 full", action: "replace" },
        gradingContext,
        homework
      );

      // Question 2: deduct style
      await executeGradeQuestion(
        { index: 2, score: 30, feedback: "Q3 full", action: "replace" },
        gradingContext,
        homework
      );
      await executeGradeQuestion(
        { index: 2, score: 5, feedback: "Q3 error", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);

      const q1Grade = grades.find((g) => g.question.index === 0);
      const q2Grade = grades.find((g) => g.question.index === 1);
      const q3Grade = grades.find((g) => g.question.index === 2);

      expect(q1Grade?.gradedQuestion.score).toBe(25); // 15 + 10
      expect(q2Grade?.gradedQuestion.score).toBe(35);
      expect(q3Grade?.gradedQuestion.score).toBe(25); // 30 - 5
    });
  });
});

describe("countGradedQuestions", () => {
  let db: DB;
  let homework: Homework;
  let gradingContext: GradingContext;

  beforeEach(async () => {
    db = createInMemoryDb() as any as DB;

    homework = createTestHomework();
    const student = createTestStudent();

    await queries.upsertHomework(db, homework);
    await queries.createQuestionsForStudent(db, homework, student);

    gradingContext = {
      db,
      studentId: student.studentId,
      questionIndex: 0,
      homeworkId: homework.id,
    };
  });

  test("should return 0 when no questions are graded", async () => {
    const count = await queries.countGradedQuestions(db, "student-1", homework.id);
    expect(count).toBe(0);
  });

  test("should count only questions with gradedAt set", async () => {
    // Grade one question
    await executeGradeQuestion(
      { index: 0, score: 25, feedback: "test", action: "replace" },
      gradingContext,
      homework
    );

    const count = await queries.countGradedQuestions(db, "student-1", homework.id);
    expect(count).toBe(1);
  });

  test("should correctly count multiple graded questions", async () => {
    await executeGradeQuestion(
      { index: 0, score: 25, feedback: "test", action: "replace" },
      gradingContext,
      homework
    );
    await executeGradeQuestion(
      { index: 1, score: 35, feedback: "test", action: "replace" },
      gradingContext,
      homework
    );
    await executeGradeQuestion(
      { index: 2, score: 28, feedback: "test", action: "replace" },
      gradingContext,
      homework
    );

    const count = await queries.countGradedQuestions(db, "student-1", homework.id);
    expect(count).toBe(3);
  });
});
