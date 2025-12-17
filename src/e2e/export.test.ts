import { describe, it, expect, beforeEach, afterEach } from "vitest";
import { render, cleanup } from "ink-testing-library";
import React from "react";
import { SimpleGrader } from "../simple-grader";
import { createInMemoryDb, type DB } from "../db";
import type { Homework, Student } from "../schema";
import * as queries from "../db/queries";
import { unlink } from "node:fs/promises";
import { existsSync } from "node:fs";

// ============================================================================
// TEST FIXTURES
// ============================================================================

const createTestHomework = (): Homework => ({
  id: "test-export-hw-1",
  title: "Export Test Homework",
  description: "A test homework for Export E2E tests",
  totalPoints: 100,
  questions: [
    { title: "Question One", description: "First question", totalPoints: 40 },
    { title: "Question Two", description: "Second question", totalPoints: 60 },
  ],
});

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
 * Wait for text to NOT appear in the frame
 */
async function waitForNoText(
  instance: ReturnType<typeof render>,
  text: string,
  timeout = 2000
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
    escape: "\x1B",
    up: "\x1B[A",
    down: "\x1B[B",
    y: "y",
    n: "n",
    e: "e",
    q: "q",
  };
  instance.stdin.write(keyMap[key] ?? key);
}

/**
 * Type text character by character
 */
function typeText(instance: ReturnType<typeof render>, text: string): void {
  for (const char of text) {
    instance.stdin.write(char);
  }
}

/**
 * Set up graded students for a homework
 */
async function setupGradedStudents(
  db: DB,
  homework: Homework,
  students: { studentId: string; name: string; scores: number[] }[]
): Promise<void> {
  for (const s of students) {
    const student: Student = {
      studentId: s.studentId,
      name: s.name,
      gradePerQuestion: [],
      totalGrade: 0,
    };
    await queries.createQuestionsForStudent(db, homework, student);

    for (let i = 0; i < s.scores.length; i++) {
      await queries.updateGrade(
        db,
        s.studentId,
        i,
        homework.id,
        s.scores[i]!,
        `Feedback for Q${i + 1}`
      );
    }
  }
}

/**
 * Clean up test export files
 */
async function cleanupTestFiles(patterns: string[]): Promise<void> {
  for (const pattern of patterns) {
    if (existsSync(pattern)) {
      try {
        await unlink(pattern);
      } catch {
        // Ignore errors
      }
    }
  }
}

// ============================================================================
// TEST SUITE
// ============================================================================

describe("Export Mode E2E Tests", () => {
  let db: DB;
  let homework: Homework;

  beforeEach(async () => {
    db = createInMemoryDb() as any as DB;
    homework = createTestHomework();
    await queries.upsertHomework(db, homework);

    // Set up some graded students
    await setupGradedStudents(db, homework, [
      { studentId: "student-1", name: "Alice", scores: [35, 50] },
      { studentId: "student-2", name: "Bob", scores: [30, 35] },
      { studentId: "student-3", name: "Charlie", scores: [40, 60] },
    ]);
  });

  afterEach(async () => {
    cleanup();
    // Clean up any test export files
    await cleanupTestFiles([
      "./export_test_homework_grades_*.csv",
      "./export_test_homework_grades_*.xlsx",
      "./test_export.csv",
      "./test_export.xlsx",
    ]);
  });

  // ============================================================================
  // SCENARIO 1: Homework Selection
  // ============================================================================
  describe("Scenario 1: Homework Selection", () => {
    it("should display list of homeworks for export", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "EXPORT GRADES");
      await waitForText(instance, "Export Test Homework");

      instance.unmount();
    });

    it("should navigate to scope selection on Enter", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");

      await waitForText(instance, "Select export scope");
      await waitForText(instance, "Export all graded students");

      instance.unmount();
    });

    it("should show message when no homeworks exist", async () => {
      const emptyDb = createInMemoryDb() as any as DB;

      const instance = render(
        React.createElement(SimpleGrader, {
          db: emptyDb,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "No homeworks found");

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 2: Scope Selection
  // ============================================================================
  describe("Scenario 2: Scope Selection", () => {
    it("should display scope options with student counts", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");

      await waitForText(instance, "Export all graded students");
      await waitForText(instance, "3 students"); // All 3 are graded

      instance.unmount();
    });

    it("should navigate to format selection on Enter", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");

      await waitForText(instance, "Select export format");
      await waitForText(instance, "CSV");
      await waitForText(instance, "Excel");

      instance.unmount();
    });

    it("should go back to homework selection on ESC", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");

      pressKey(instance, "escape");

      await waitForText(instance, "Select a homework to export");

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 3: Format Selection
  // ============================================================================
  describe("Scenario 3: Format Selection", () => {
    it("should display CSV and Excel options", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");

      await waitForText(instance, "CSV (.csv)");
      await waitForText(instance, "Excel (.xlsx)");

      instance.unmount();
    });

    it("should navigate to preview on Enter", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export format");
      pressKey(instance, "enter");

      await waitForText(instance, "EXPORT PREVIEW");

      instance.unmount();
    });

    it("should go back to scope selection on ESC", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export format");

      pressKey(instance, "escape");

      await waitForText(instance, "Select export scope");

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 4: Preview View
  // ============================================================================
  describe("Scenario 4: Preview View", () => {
    it("should display table with student data", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export format");
      pressKey(instance, "enter");

      await waitForText(instance, "EXPORT PREVIEW");
      await waitForText(instance, "Alice");
      await waitForText(instance, "Bob");
      await waitForText(instance, "Charlie");

      instance.unmount();
    });

    it("should show summary (X students, Y questions)", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export format");
      pressKey(instance, "enter");

      await waitForText(instance, "3 students");
      await waitForText(instance, "2 questions");

      instance.unmount();
    });

    it("should navigate to location input on Enter", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export format");
      pressKey(instance, "enter");
      await waitForText(instance, "EXPORT PREVIEW");
      pressKey(instance, "enter");

      await waitForText(instance, "EXPORT LOCATION");

      instance.unmount();
    });

    it("should go back to format selection on ESC", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export format");
      pressKey(instance, "enter");
      await waitForText(instance, "EXPORT PREVIEW");

      pressKey(instance, "escape");

      await waitForText(instance, "Select export format");

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 5: Location Input
  // ============================================================================
  describe("Scenario 5: Location Input", () => {
    it("should display default filename suggestion", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export format");
      pressKey(instance, "enter");
      await waitForText(instance, "EXPORT PREVIEW");
      pressKey(instance, "enter");

      await waitForText(instance, "EXPORT LOCATION");
      await waitForText(instance, "export_test_homework");
      await waitForText(instance, ".csv");

      instance.unmount();
    });

    it("should go back to preview on ESC", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export format");
      pressKey(instance, "enter");
      await waitForText(instance, "EXPORT PREVIEW");
      pressKey(instance, "enter");
      await waitForText(instance, "EXPORT LOCATION");

      pressKey(instance, "escape");

      await waitForText(instance, "EXPORT PREVIEW");

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 6: Full Flow E2E
  // ============================================================================
  describe("Scenario 6: Full Flow E2E", () => {
    it("should complete full CSV export flow", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      // 1. Select homework
      await waitForText(instance, "EXPORT GRADES");
      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");

      // 2. Select scope (graded only)
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");

      // 3. Select format (CSV)
      await waitForText(instance, "Select export format");
      pressKey(instance, "enter");

      // 4. Preview
      await waitForText(instance, "EXPORT PREVIEW");
      await waitForText(instance, "Alice");
      pressKey(instance, "enter");

      // 5. Location - use default path
      await waitForText(instance, "EXPORT LOCATION");
      await waitForText(instance, ".csv");

      // Get the suggested path from the frame
      const frame = instance.lastFrame();
      const pathMatch = frame?.match(/\.\/(export_test_homework_grades_\d{4}-\d{2}-\d{2}\.csv)/);
      const expectedPath = pathMatch ? `./${pathMatch[1]}` : null;

      pressKey(instance, "enter");

      // 6. Wait for export to complete
      await waitForText(instance, "EXPORT COMPLETE", 10000);
      await waitForText(instance, "Successfully exported");

      instance.unmount();

      // Verify file was created (use glob pattern since filename contains date)
      if (expectedPath) {
        expect(existsSync(expectedPath)).toBe(true);
        // Clean up
        await unlink(expectedPath);
      }
    });

    it("should allow exporting another after completion", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      // Complete first export
      await waitForText(instance, "Export Test Homework");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export format");
      pressKey(instance, "enter");
      await waitForText(instance, "EXPORT PREVIEW");
      pressKey(instance, "enter");
      await waitForText(instance, "EXPORT LOCATION");
      pressKey(instance, "enter");
      await waitForText(instance, "EXPORT COMPLETE", 10000);

      // Press Enter to export another
      pressKey(instance, "enter");

      // Should be back at homework selection
      await waitForText(instance, "Select a homework to export");

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 7: Edge Cases
  // ============================================================================
  describe("Scenario 7: Edge Cases", () => {
    it("should show no data message when no graded students match scope", async () => {
      // Create a homework with no graded students
      const emptyHomework: Homework = {
        id: "empty-hw",
        title: "Empty Homework",
        description: "No graded students",
        totalPoints: 100,
        questions: [{ title: "Q1", description: "Test", totalPoints: 100 }],
      };
      await queries.upsertHomework(db, emptyHomework);

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "export",
        })
      );

      await waitForText(instance, "EXPORT GRADES");
      // Wait for homeworks to load, then navigate to the empty homework
      await waitForText(instance, "Export Test Homework");
      await waitForText(instance, "Empty Homework");
      pressKey(instance, "down");
      await new Promise((resolve) => setTimeout(resolve, 100));
      pressKey(instance, "enter");
      await waitForText(instance, "Select export scope");
      pressKey(instance, "enter");
      await waitForText(instance, "Select export format");
      pressKey(instance, "enter");

      await waitForText(instance, "NO DATA TO EXPORT");

      instance.unmount();
    });
  });
});
