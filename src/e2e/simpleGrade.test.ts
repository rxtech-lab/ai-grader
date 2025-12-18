import { describe, it, expect, beforeEach, afterEach } from "vitest";
import { render, cleanup } from "ink-testing-library";
import React from "react";
import { SimpleGrader } from "../simple-grader";
import { createInMemoryDb, type DB } from "../db";
import { createMockGrader } from "../agent/grader";
import type { Homework, Submission, Student } from "../schema";
import * as queries from "../db/queries";

// ============================================================================
// TEST FIXTURES
// ============================================================================

const createTestHomework = (): Homework => ({
  id: "test-hw-1",
  title: "Test Homework",
  description: "A test homework for E2E tests",
  totalPoints: 100,
  questions: [
    { title: "Question 1", description: "First question", totalPoints: 50 },
    { title: "Question 2", description: "Second question", totalPoints: 50 },
  ],
});

const createTestSubmissions = (): Submission[] => [
  {
    student: {
      studentId: "student-1",
      name: "Alice",
      gradePerQuestion: [],
      totalGrade: 0,
    },
    filePath: "/fake/path/Alice_student-1.pdf",
  },
  {
    student: {
      studentId: "student-2",
      name: "Bob",
      gradePerQuestion: [],
      totalGrade: 0,
    },
    filePath: "/fake/path/Bob_student-2.pdf",
  },
];

// ============================================================================
// HELPER FUNCTIONS
// ============================================================================

/**
 * Wait for a specific text to appear in the last frame
 */
async function waitForText(
  instance: ReturnType<typeof render>,
  text: string,
  timeout = 5000
): Promise<void> {
  const start = Date.now();
  while (Date.now() - start < timeout) {
    const frame = instance.lastFrame();
    if (frame?.includes(text)) return;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  throw new Error(
    `Timeout waiting for text: "${text}". Last frame: ${instance.lastFrame()}`
  );
}

/**
 * Press a key
 */
function pressKey(instance: ReturnType<typeof render>, key: string): void {
  const keyMap: Record<string, string> = {
    enter: "\r",
    y: "y",
    n: "n",
    q: "q",
  };
  instance.stdin.write(keyMap[key] ?? key);
}

/**
 * Set up pre-graded state for a student
 */
async function setupAlreadyGraded(
  db: DB,
  homework: Homework,
  studentId: string,
  scores: number[]
): Promise<void> {
  const student: Student = {
    studentId,
    name: studentId,
    gradePerQuestion: [],
    totalGrade: 0,
  };
  await queries.createQuestionsForStudent(db, homework, student);

  for (let i = 0; i < scores.length; i++) {
    await queries.updateGrade(
      db,
      studentId,
      i,
      homework.id,
      scores[i]!,
      `Pre-graded feedback for Q${i + 1}`
    );
  }
}

/**
 * Set up partially graded state for a student (incomplete grading)
 * Only grades some questions, leaving others with score=0
 */
async function setupPartiallyGraded(
  db: DB,
  homework: Homework,
  studentId: string,
  partialScores: { index: number; score: number }[]
): Promise<void> {
  const student: Student = {
    studentId,
    name: studentId,
    gradePerQuestion: [],
    totalGrade: 0,
  };
  await queries.createQuestionsForStudent(db, homework, student);

  for (const { index, score } of partialScores) {
    await queries.updateGrade(
      db,
      studentId,
      index,
      homework.id,
      score,
      `Partial feedback for Q${index + 1}`
    );
  }
}

// ============================================================================
// TEST SUITE
// ============================================================================

describe("SimpleGrader E2E Tests", () => {
  let db: DB;
  let homework: Homework;
  let submissions: Submission[];

  beforeEach(async () => {
    db = createInMemoryDb() as any as DB;
    homework = createTestHomework();
    submissions = createTestSubmissions();
    await queries.upsertHomework(db, homework);
  });

  afterEach(() => {
    cleanup();
  });

  // ============================================================================
  // SCENARIO 1: No submissions found
  // ============================================================================
  describe("Scenario 1: No submissions found", () => {
    it(
      "should show done state immediately with 0 students when no submissions",
      async () => {
        const instance = render(
          React.createElement(SimpleGrader, {
            db,
            skipSandbox: true,
            initialMode: "grade",
            initialHomework: homework,
            initialSubmissions: [], // No submissions
          })
        );

        // With 0 submissions, it should show done state
        await waitForText(instance, "0", 2000);

        instance.unmount();
      },
      5000
    );
  });

  // ============================================================================
  // SCENARIO 2: Grade both students (Y → grade → Y → grade)
  // ============================================================================
  describe("Scenario 2: Confirm both and grade both", () => {
    it("should grade both students when Y is pressed for each", async () => {
      const mockGrader = createMockGrader({ delay: 5 });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          grader: mockGrader,
          skipSandbox: true,
          initialMode: "grade",
          initialHomework: homework,
          initialSubmissions: submissions,
        })
      );

      // First student: confirm grade
      await waitForText(instance, "Alice");
      await waitForText(instance, "Ready to grade");
      pressKey(instance, "y");

      // Wait for grading to complete
      await waitForText(instance, "Completed", 10000);

      // Move to next student
      pressKey(instance, "y");

      // Second student: confirm grade
      await waitForText(instance, "Bob");
      await waitForText(instance, "Ready to grade");
      pressKey(instance, "y");

      // Wait for grading to complete
      await waitForText(instance, "Completed", 10000);

      // Move to done
      pressKey(instance, "y");

      // Should show done state
      await waitForText(instance, "graded");

      // Verify both students are graded in DB
      const student1GradedCount = await queries.countGradedQuestions(
        db,
        "student-1",
        homework.id
      );
      const student2GradedCount = await queries.countGradedQuestions(
        db,
        "student-2",
        homework.id
      );
      expect(student1GradedCount).toBe(2);
      expect(student2GradedCount).toBe(2);

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 3: Skip both students (N → N → done)
  // ============================================================================
  describe("Scenario 3: Skip both students", () => {
    it("should skip both students and go to done state", async () => {
      const mockGrader = createMockGrader({ delay: 5 });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          grader: mockGrader,
          skipSandbox: true,
          initialMode: "grade",
          initialHomework: homework,
          initialSubmissions: submissions,
        })
      );

      // First student - skip
      await waitForText(instance, "Alice");
      pressKey(instance, "n");

      // Second student - skip
      await waitForText(instance, "Bob");
      pressKey(instance, "n");

      // Should go to done state
      await waitForText(instance, "graded");

      // Verify no students are graded in DB
      const student1GradedCount = await queries.countGradedQuestions(
        db,
        "student-1",
        homework.id
      );
      const student2GradedCount = await queries.countGradedQuestions(
        db,
        "student-2",
        homework.id
      );
      expect(student1GradedCount).toBe(0);
      expect(student2GradedCount).toBe(0);

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 4: Already graded first (regrade), grade second
  // ============================================================================
  describe("Scenario 4: Already graded first (regrade), grade second", () => {
    it("should show regrade prompt for first student and grade both", async () => {
      // Pre-grade first student
      await setupAlreadyGraded(db, homework, "student-1", [45, 40]);

      const mockGrader = createMockGrader({ delay: 5, scores: [48, 47] });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          grader: mockGrader,
          skipSandbox: true,
          initialMode: "grade",
          initialHomework: homework,
          initialSubmissions: submissions,
        })
      );

      // First student should show "already graded" message
      await waitForText(instance, "Alice");
      await waitForText(instance, "already been graded");

      // Confirm regrade
      pressKey(instance, "y");

      // Wait for grading to complete
      await waitForText(instance, "Completed", 10000);

      // Move to second student
      pressKey(instance, "y");

      // Second student should NOT show "already graded"
      await waitForText(instance, "Bob");
      await waitForText(instance, "Ready to grade");

      // Grade second student
      pressKey(instance, "y");
      await waitForText(instance, "Completed", 10000);

      pressKey(instance, "y");
      await waitForText(instance, "graded");

      // Verify both are graded
      const student1GradedCount = await queries.countGradedQuestions(
        db,
        "student-1",
        homework.id
      );
      const student2GradedCount = await queries.countGradedQuestions(
        db,
        "student-2",
        homework.id
      );
      expect(student1GradedCount).toBe(2);
      expect(student2GradedCount).toBe(2);

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 5: Already graded first (skip), grade second
  // ============================================================================
  describe("Scenario 5: Already graded first (skip), grade second", () => {
    it("should skip first student regrade and grade second", async () => {
      // Pre-grade first student
      await setupAlreadyGraded(db, homework, "student-1", [45, 40]);

      const mockGrader = createMockGrader({ delay: 5, scores: [48, 47] });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          grader: mockGrader,
          skipSandbox: true,
          initialMode: "grade",
          initialHomework: homework,
          initialSubmissions: submissions,
        })
      );

      // First student - skip regrade
      await waitForText(instance, "Alice");
      await waitForText(instance, "already been graded");
      pressKey(instance, "n"); // Skip

      // Second student - grade
      await waitForText(instance, "Bob");
      await waitForText(instance, "Ready to grade");
      pressKey(instance, "y");

      await waitForText(instance, "Completed", 10000);
      pressKey(instance, "y");

      await waitForText(instance, "graded");

      // Verify first student grades unchanged (original scores), second student graded
      const student1Grades = await queries.getStudentGrades(
        db,
        "student-1",
        homework.id
      );
      expect(student1Grades[0]?.gradedQuestion.score).toBe(45); // Original score
      expect(student1Grades[1]?.gradedQuestion.score).toBe(40); // Original score

      const student2GradedCount = await queries.countGradedQuestions(
        db,
        "student-2",
        homework.id
      );
      expect(student2GradedCount).toBe(2);

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 6: Both already graded, regrade both
  // ============================================================================
  describe("Scenario 6: Both already graded, regrade both", () => {
    it("should show regrade prompt for both and regrade both", async () => {
      // Pre-grade both students
      await setupAlreadyGraded(db, homework, "student-1", [45, 40]);
      await setupAlreadyGraded(db, homework, "student-2", [30, 35]);

      const mockGrader = createMockGrader({ delay: 5, scores: [48, 47] });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          grader: mockGrader,
          skipSandbox: true,
          initialMode: "grade",
          initialHomework: homework,
          initialSubmissions: submissions,
        })
      );

      // First student - regrade
      await waitForText(instance, "Alice");
      await waitForText(instance, "already been graded");
      pressKey(instance, "y");
      await waitForText(instance, "Completed", 10000);
      pressKey(instance, "y");

      // Second student - also shows regrade
      await waitForText(instance, "Bob");
      await waitForText(instance, "already been graded");
      pressKey(instance, "y");
      await waitForText(instance, "Completed", 10000);
      pressKey(instance, "y");

      await waitForText(instance, "graded");

      // Verify both are regraded with new scores
      const student1Grades = await queries.getStudentGrades(
        db,
        "student-1",
        homework.id
      );
      expect(student1Grades[0]?.gradedQuestion.score).toBe(48); // New score
      expect(student1Grades[1]?.gradedQuestion.score).toBe(47); // New score

      const student2Grades = await queries.getStudentGrades(
        db,
        "student-2",
        homework.id
      );
      expect(student2Grades[0]?.gradedQuestion.score).toBe(48); // New score
      expect(student2Grades[1]?.gradedQuestion.score).toBe(47); // New score

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 7: Grades preserved after homework re-upsert
  // ============================================================================
  describe("Scenario 7: Grades preserved after homework re-upsert", () => {
    it("should preserve grades when homework is upserted again", async () => {
      // Pre-grade first student
      await setupAlreadyGraded(db, homework, "student-1", [45, 40]);

      // Verify grades exist
      const gradesBefore = await queries.countGradedQuestions(
        db,
        "student-1",
        homework.id
      );
      expect(gradesBefore).toBe(2);

      // Re-upsert the same homework (simulating app restart/reload)
      await queries.upsertHomework(db, homework);

      // Grades should still exist
      const gradesAfter = await queries.countGradedQuestions(
        db,
        "student-1",
        homework.id
      );
      expect(gradesAfter).toBe(2);

      // Verify the scores are unchanged
      const studentGrades = await queries.getStudentGrades(
        db,
        "student-1",
        homework.id
      );
      expect(studentGrades[0]?.gradedQuestion.score).toBe(45);
      expect(studentGrades[1]?.gradedQuestion.score).toBe(40);
    });
  });

  // ============================================================================
  // SCENARIO 8: Grades deleted and replaced when regrading
  // ============================================================================
  describe("Scenario 8: Grades deleted and replaced when regrading", () => {
    it("should replace old grades with new grades when regrading", async () => {
      // Pre-grade first student with initial scores
      await setupAlreadyGraded(db, homework, "student-1", [45, 40]);

      // Verify original grades
      const gradesBefore = await queries.getStudentGrades(
        db,
        "student-1",
        homework.id
      );
      expect(gradesBefore[0]?.gradedQuestion.score).toBe(45);
      expect(gradesBefore[1]?.gradedQuestion.score).toBe(40);

      // Create mock grader with different scores
      const mockGrader = createMockGrader({ delay: 5, scores: [48, 47] });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          grader: mockGrader,
          skipSandbox: true,
          initialMode: "grade",
          initialHomework: homework,
          initialSubmissions: submissions,
        })
      );

      // First student - regrade
      await waitForText(instance, "Alice");
      await waitForText(instance, "already been graded");
      pressKey(instance, "y"); // Confirm regrade
      await waitForText(instance, "Completed", 10000);

      // Verify grades are replaced with new scores (not appended)
      const gradesAfter = await queries.getStudentGrades(
        db,
        "student-1",
        homework.id
      );
      expect(gradesAfter.length).toBe(2); // Still 2 questions
      expect(gradesAfter[0]?.gradedQuestion.score).toBe(48); // New score
      expect(gradesAfter[1]?.gradedQuestion.score).toBe(47); // New score

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 9: Partial grades cleared when regrading incomplete student
  // ============================================================================
  describe("Scenario 9: Partial grades cleared when regrading", () => {
    it("should clear partial grades and regrade from scratch", async () => {
      // Set up partially graded student (only Q1 graded, Q2 has score=0)
      await setupPartiallyGraded(db, homework, "student-1", [{ index: 0, score: 45 }]);

      // Verify partial grades exist
      const gradesBefore = await queries.getStudentGrades(
        db,
        "student-1",
        homework.id
      );
      expect(gradesBefore.length).toBe(2); // Both questions exist
      expect(gradesBefore[0]?.gradedQuestion.score).toBe(45); // Q1 graded
      expect(gradesBefore[1]?.gradedQuestion.score).toBe(0); // Q2 not graded

      // Create mock grader with new scores
      const mockGrader = createMockGrader({ delay: 5, scores: [48, 47] });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          grader: mockGrader,
          skipSandbox: true,
          initialMode: "grade",
          initialHomework: homework,
          initialSubmissions: submissions,
        })
      );

      // First student - should show ready to grade (partial grades don't count as "already graded")
      await waitForText(instance, "Alice");
      pressKey(instance, "y"); // Confirm grade
      await waitForText(instance, "Completed", 10000);

      // Verify all grades are fresh (partial grades were cleared)
      const gradesAfter = await queries.getStudentGrades(
        db,
        "student-1",
        homework.id
      );
      expect(gradesAfter.length).toBe(2);
      expect(gradesAfter[0]?.gradedQuestion.score).toBe(48); // New score
      expect(gradesAfter[1]?.gradedQuestion.score).toBe(47); // New score

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 10: Existing grades displayed for pre-graded students
  // ============================================================================
  describe("Scenario 10: Existing grades displayed for pre-graded students", () => {
    it("should display existing scores from DB when viewing pre-graded student", async () => {
      // Pre-grade first student with specific scores
      await setupAlreadyGraded(db, homework, "student-1", [45, 40]);

      const mockGrader = createMockGrader({ delay: 5 });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          grader: mockGrader,
          skipSandbox: true,
          initialMode: "grade",
          initialHomework: homework,
          initialSubmissions: submissions,
        })
      );

      // First student should show with existing grades displayed
      await waitForText(instance, "Alice");
      await waitForText(instance, "already been graded");

      // The existing scores should be visible in the UI
      // Q1: 45/50, Q2: 40/50, Total: 85/100
      await waitForText(instance, "85/100"); // Total score from existing grades

      instance.unmount();
    });
  });
});
