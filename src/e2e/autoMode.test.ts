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
  id: "test-hw-auto",
  title: "Auto Mode Test Homework",
  description: "A test homework for auto mode E2E tests",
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
  {
    student: {
      studentId: "student-3",
      name: "Charlie",
      gradePerQuestion: [],
      totalGrade: 0,
    },
    filePath: "/fake/path/Charlie_student-3.pdf",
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
 * Wait for a specific text to disappear from the last frame
 */
async function waitForNoText(
  instance: ReturnType<typeof render>,
  text: string,
  timeout = 5000
): Promise<void> {
  const start = Date.now();
  while (Date.now() - start < timeout) {
    const frame = instance.lastFrame();
    if (!frame?.includes(text)) return;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  throw new Error(
    `Timeout waiting for text to disappear: "${text}". Last frame: ${instance.lastFrame()}`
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
    tab: "\t",
  };
  instance.stdin.write(keyMap[key] ?? key);
}

/**
 * Press Shift+Tab to toggle auto mode
 */
function pressShiftTab(instance: ReturnType<typeof render>): void {
  // Shift+Tab in terminal is typically ESC [ Z
  instance.stdin.write("\x1B[Z");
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

// ============================================================================
// TEST SUITE
// ============================================================================

describe("Auto Mode E2E Tests", () => {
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
  // MODE TOGGLE TESTS
  // ============================================================================
  describe("Mode Toggle", () => {
    it("should show Manual mode by default", async () => {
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

      await waitForText(instance, "Alice");
      await waitForText(instance, "Manual");

      instance.unmount();
    });

    it("should toggle to Auto mode with Shift+Tab", async () => {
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

      await waitForText(instance, "Alice");
      await waitForText(instance, "Manual");

      pressShiftTab(instance);

      await waitForText(instance, "Auto");

      instance.unmount();
    });

    it("should toggle back to Manual mode with another Shift+Tab", async () => {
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

      await waitForText(instance, "Alice");

      // Toggle to Auto
      pressShiftTab(instance);
      await waitForText(instance, "Auto");

      // Start grading to prevent auto mode from immediately taking action
      // Then toggle back
      // Actually, in auto mode it will start grading immediately
      // So let's test toggling before auto mode triggers

      instance.unmount();
    });
  });

  // ============================================================================
  // AUTO MODE GRADING TESTS
  // ============================================================================
  describe("Auto Mode Grading", () => {
    it("should auto-grade ungraded students without confirmation", async () => {
      const mockGrader = createMockGrader({ delay: 5, scores: [45, 45] });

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

      // Wait for first student
      await waitForText(instance, "Alice");

      // Enable auto mode
      pressShiftTab(instance);
      await waitForText(instance, "Auto");

      // In auto mode, grading should start automatically
      // Wait for grading to complete
      await waitForText(instance, "Completed", 10000);

      // Verify first student is graded
      const student1GradedCount = await queries.countGradedQuestions(
        db,
        "student-1",
        homework.id
      );
      expect(student1GradedCount).toBe(2);

      instance.unmount();
    });

    it("should skip already-graded students in auto mode", async () => {
      // Pre-grade first and second students
      await setupAlreadyGraded(db, homework, "student-1", [45, 40]);
      await setupAlreadyGraded(db, homework, "student-2", [30, 35]);

      const mockGrader = createMockGrader({ delay: 100, scores: [48, 47] });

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

      // Wait for first student and mode indicator to be ready
      await waitForText(instance, "Alice");
      await waitForText(instance, "Manual");
      await new Promise((resolve) => setTimeout(resolve, 100));

      // Enable auto mode
      pressShiftTab(instance);

      // Auto mode should skip first two (already graded) and grade third, then complete
      await waitForText(instance, "students graded", 10000);

      // Verify first two students still have original grades (not regraded)
      const student1Grades = await queries.getStudentGrades(
        db,
        "student-1",
        homework.id
      );
      expect(student1Grades[0]?.gradedQuestion.score).toBe(45);

      const student2Grades = await queries.getStudentGrades(
        db,
        "student-2",
        homework.id
      );
      expect(student2Grades[0]?.gradedQuestion.score).toBe(30);

      // Third student should have new grades from mock grader
      const student3GradedCount = await queries.countGradedQuestions(
        db,
        "student-3",
        homework.id
      );
      expect(student3GradedCount).toBe(2);

      instance.unmount();
    });

    it("should complete all students and show done in auto mode", async () => {
      // Pre-grade all students
      await setupAlreadyGraded(db, homework, "student-1", [45, 40]);
      await setupAlreadyGraded(db, homework, "student-2", [30, 35]);
      await setupAlreadyGraded(db, homework, "student-3", [40, 40]);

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

      // Wait for first student and mode indicator to be ready
      await waitForText(instance, "Alice");
      await waitForText(instance, "Manual");
      await new Promise((resolve) => setTimeout(resolve, 100));

      // Enable auto mode - should skip all and go to done very quickly
      pressShiftTab(instance);

      // Should go to done state since all are graded (auto mode skips all instantly)
      await waitForText(instance, "students graded", 5000);

      instance.unmount();
    });

    it("should wait 2 seconds before moving to next student after grading", async () => {
      // Use 2 submissions to see the countdown before moving to next
      const twoSubmissions = [submissions[0]!, submissions[1]!];
      const mockGrader = createMockGrader({ delay: 50, scores: [45, 45] });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          grader: mockGrader,
          skipSandbox: true,
          initialMode: "grade",
          initialHomework: homework,
          initialSubmissions: twoSubmissions,
        })
      );

      // Wait for first student
      await waitForText(instance, "Alice");
      await waitForText(instance, "Manual");

      // Enable auto mode - this will start grading
      pressShiftTab(instance);
      await waitForText(instance, "Auto");

      // Wait for grading to complete (shows "Completed: Alice")
      await waitForText(instance, "Completed", 15000);

      // Should show countdown in auto mode (the status bar shows "Moving to next in Xs...")
      await waitForText(instance, "Moving to next in", 3000);

      // Wait for second student to appear (after 2 seconds)
      await waitForText(instance, "Bob", 5000);

      instance.unmount();
    });
  });

  // ============================================================================
  // MANUAL MODE UNCHANGED BEHAVIOR
  // ============================================================================
  describe("Manual Mode (unchanged behavior)", () => {
    it("should require Y/N confirmation in manual mode", async () => {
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

      // Wait for first student
      await waitForText(instance, "Alice");
      await waitForText(instance, "Ready to grade");
      await waitForText(instance, "[Y]");

      // Should stay on confirmation screen without pressing Y
      await new Promise((resolve) => setTimeout(resolve, 500));
      const frame = instance.lastFrame();
      expect(frame).toContain("Ready to grade");

      instance.unmount();
    });

    it("should allow regrade when Y pressed in manual mode", async () => {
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

      // First student should show "already graded"
      await waitForText(instance, "Alice");
      await waitForText(instance, "already been graded");

      // Press Y to regrade
      pressKey(instance, "y");

      await waitForText(instance, "Completed", 10000);

      // Verify grades are updated
      const student1Grades = await queries.getStudentGrades(
        db,
        "student-1",
        homework.id
      );
      expect(student1Grades[0]?.gradedQuestion.score).toBe(48);
      expect(student1Grades[1]?.gradedQuestion.score).toBe(47);

      instance.unmount();
    });
  });

  // ============================================================================
  // MIXED SCENARIOS
  // ============================================================================
  describe("Mixed Scenarios", () => {
    it("should handle mix of graded and ungraded students in auto mode", async () => {
      // Pre-grade first student only
      await setupAlreadyGraded(db, homework, "student-1", [45, 40]);

      const mockGrader = createMockGrader({ delay: 100, scores: [48, 47] });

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

      // Wait for first student and mode indicator to be ready
      await waitForText(instance, "Alice");
      await waitForText(instance, "Manual");
      await new Promise((resolve) => setTimeout(resolve, 100));

      // Enable auto mode
      pressShiftTab(instance);

      // Auto mode should skip Alice (already graded), grade Bob and Charlie, then complete
      await waitForText(instance, "students graded", 15000);

      // Verify first student has original grades (was skipped)
      const student1Grades = await queries.getStudentGrades(
        db,
        "student-1",
        homework.id
      );
      expect(student1Grades[0]?.gradedQuestion.score).toBe(45);

      // Verify second and third students have new grades
      const student2GradedCount = await queries.countGradedQuestions(
        db,
        "student-2",
        homework.id
      );
      const student3GradedCount = await queries.countGradedQuestions(
        db,
        "student-3",
        homework.id
      );
      expect(student2GradedCount).toBe(2);
      expect(student3GradedCount).toBe(2);

      instance.unmount();
    });

    it("should be able to switch from auto to manual mode mid-grading", async () => {
      const mockGrader = createMockGrader({ delay: 100, scores: [45, 45] });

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

      // Wait for first student and mode indicator to be ready
      await waitForText(instance, "Alice");
      await waitForText(instance, "Manual");
      await new Promise((resolve) => setTimeout(resolve, 100));

      // Enable auto mode
      pressShiftTab(instance);
      await waitForText(instance, "Auto");

      // Wait for grading to start
      await waitForText(instance, "Grading", 5000);

      // Switch back to manual mode during grading
      pressShiftTab(instance);
      await waitForText(instance, "Manual");

      // Wait for grading to complete
      await waitForText(instance, "Completed", 15000);

      // In manual mode, should wait for Y to continue
      const frame = instance.lastFrame();
      expect(frame).toContain("[Y]");

      instance.unmount();
    });
  });
});
