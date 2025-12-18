import { describe, it, expect, beforeEach, afterEach } from "vitest";
import { render, cleanup } from "ink-testing-library";
import React from "react";
import { SimpleGrader } from "../simple-grader";
import { createInMemoryDb, type DB } from "../db";
import type { Homework } from "../schema";
import * as queries from "../db/queries";

// ============================================================================
// TEST FIXTURES
// ============================================================================

const createTestHomework = (): Homework => ({
  id: "test-hw-usage",
  title: "Usage Test Homework",
  description: "A test homework for usage E2E tests",
  totalPoints: 100,
  questions: [
    { title: "Question 1", description: "First question", totalPoints: 50 },
    { title: "Question 2", description: "Second question", totalPoints: 50 },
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
 * Press a key
 */
function pressKey(instance: ReturnType<typeof render>, key: string): void {
  const keyMap: Record<string, string> = {
    enter: "\r",
    escape: "\u001B",
    up: "\u001B[A",
    down: "\u001B[B",
  };
  instance.stdin.write(keyMap[key] ?? key);
}

/**
 * Set up usage data for a student
 */
async function setupUsageData(
  db: DB,
  homework: Homework,
  studentId: string,
  studentName: string,
  usageData: {
    inputTokens: number;
    outputTokens: number;
    cacheReadTokens: number;
    cacheCreationTokens: number;
    totalCostUsd: number;
    model: string;
  }
): Promise<void> {
  await queries.upsertStudent(db, studentId, studentName);
  await queries.upsertUsage(db, studentId, homework.id, usageData);
}

// ============================================================================
// TEST SUITE
// ============================================================================

describe("Usage Page E2E Tests", () => {
  let db: DB;
  let homework: Homework;

  beforeEach(async () => {
    db = createInMemoryDb() as any as DB;
    homework = createTestHomework();
    await queries.upsertHomework(db, homework);
  });

  afterEach(() => {
    cleanup();
  });

  // ============================================================================
  // SCENARIO 1: No usage data
  // ============================================================================
  describe("Scenario 1: No usage data", () => {
    it("should show empty state when no usage data exists", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "usage",
        })
      );

      // Should show "API USAGE" header
      await waitForText(instance, "API USAGE");

      // Should show no usage data message for total
      await waitForText(instance, "No usage data recorded yet");

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 2: View total usage across all homeworks
  // ============================================================================
  describe("Scenario 2: View total usage", () => {
    it("should display total usage across all homeworks", async () => {
      // Setup usage data for two students
      await setupUsageData(db, homework, "student-1", "Alice", {
        inputTokens: 1000,
        outputTokens: 500,
        cacheReadTokens: 200,
        cacheCreationTokens: 100,
        totalCostUsd: 0.05,
        model: "claude-3-opus",
      });

      await setupUsageData(db, homework, "student-2", "Bob", {
        inputTokens: 2000,
        outputTokens: 1000,
        cacheReadTokens: 300,
        cacheCreationTokens: 150,
        totalCostUsd: 0.1,
        model: "claude-3-opus",
      });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "usage",
        })
      );

      // Should show total usage summary
      await waitForText(instance, "Total Usage (All Homeworks)");
      await waitForText(instance, "3,000"); // Total input tokens: 1000 + 2000
      await waitForText(instance, "$0.15"); // Total cost: 0.05 + 0.10

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 3: Select homework and view per-student usage
  // ============================================================================
  describe("Scenario 3: View per-student usage", () => {
    it("should show per-student usage after selecting homework", async () => {
      await setupUsageData(db, homework, "student-1", "Alice", {
        inputTokens: 1500,
        outputTokens: 750,
        cacheReadTokens: 250,
        cacheCreationTokens: 125,
        totalCostUsd: 0.075,
        model: "claude-3-opus",
      });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "usage",
        })
      );

      // Wait for homework list
      await waitForText(instance, "Usage Test Homework");

      // Select the homework
      pressKey(instance, "enter");

      // Should show student usage table
      await waitForText(instance, "Alice");
      await waitForText(instance, "1,500"); // Input tokens

      // Should show homework total
      await waitForText(instance, "Homework Total");

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 4: Navigate back with ESC
  // ============================================================================
  describe("Scenario 4: ESC navigation", () => {
    it("should navigate back to homework list on ESC", async () => {
      await setupUsageData(db, homework, "student-1", "Alice", {
        inputTokens: 1000,
        outputTokens: 500,
        cacheReadTokens: 200,
        cacheCreationTokens: 100,
        totalCostUsd: 0.05,
        model: "claude-3-opus",
      });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "usage",
        })
      );

      // Select homework
      await waitForText(instance, "Usage Test Homework");
      pressKey(instance, "enter");

      // Should be in student usage view
      await waitForText(instance, "Alice");

      // Press ESC to go back
      pressKey(instance, "escape");

      // Should be back at homework selection
      await waitForText(instance, "Select a homework to view");

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 5: Multiple homeworks with usage
  // ============================================================================
  describe("Scenario 5: Multiple homeworks", () => {
    it("should aggregate usage across multiple homeworks", async () => {
      // Create second homework
      const homework2: Homework = {
        id: "test-hw-usage-2",
        title: "Second Usage Homework",
        description: "Another homework",
        totalPoints: 50,
        questions: [{ title: "Q1", description: "Question", totalPoints: 50 }],
      };
      await queries.upsertHomework(db, homework2);

      // Add usage to both homeworks
      await setupUsageData(db, homework, "student-1", "Alice", {
        inputTokens: 1000,
        outputTokens: 500,
        cacheReadTokens: 200,
        cacheCreationTokens: 100,
        totalCostUsd: 0.05,
        model: "claude-3-opus",
      });

      await setupUsageData(db, homework2, "student-1", "Alice", {
        inputTokens: 500,
        outputTokens: 250,
        cacheReadTokens: 100,
        cacheCreationTokens: 50,
        totalCostUsd: 0.025,
        model: "claude-3-opus",
      });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "usage",
        })
      );

      // Total should aggregate both homeworks
      await waitForText(instance, "$0.075"); // 0.05 + 0.025

      // Both homeworks should be listed
      await waitForText(instance, "Usage Test Homework");
      await waitForText(instance, "Second Usage Homework");

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 6: Usage table with multiple students
  // ============================================================================
  describe("Scenario 6: Multiple students in table", () => {
    it("should display all students in the usage table", async () => {
      // Setup usage for 3 students
      await setupUsageData(db, homework, "student-1", "Alice", {
        inputTokens: 1000,
        outputTokens: 500,
        cacheReadTokens: 200,
        cacheCreationTokens: 100,
        totalCostUsd: 0.05,
        model: "claude-3-opus",
      });

      await setupUsageData(db, homework, "student-2", "Bob", {
        inputTokens: 2000,
        outputTokens: 1000,
        cacheReadTokens: 300,
        cacheCreationTokens: 150,
        totalCostUsd: 0.1,
        model: "claude-3-sonnet",
      });

      await setupUsageData(db, homework, "student-3", "Charlie", {
        inputTokens: 1500,
        outputTokens: 750,
        cacheReadTokens: 250,
        cacheCreationTokens: 125,
        totalCostUsd: 0.075,
        model: "claude-3-haiku",
      });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "usage",
        })
      );

      // Select homework
      await waitForText(instance, "Usage Test Homework");
      pressKey(instance, "enter");

      // Should show all students
      await waitForText(instance, "Alice");
      await waitForText(instance, "Bob");
      await waitForText(instance, "Charlie");

      // Should show homework total (aggregated for all 3 students)
      await waitForText(instance, "Homework Total");

      instance.unmount();
    });
  });

  // ============================================================================
  // SCENARIO 7: No homework selected initially shows no usage view
  // ============================================================================
  describe("Scenario 7: No homeworks available", () => {
    it("should show message when no homeworks exist", async () => {
      // Create fresh db without any homework
      const emptyDb = createInMemoryDb() as any as DB;

      const instance = render(
        React.createElement(SimpleGrader, {
          db: emptyDb,
          skipSandbox: true,
          initialMode: "usage",
        })
      );

      // Should show API USAGE header
      await waitForText(instance, "API USAGE");

      // Should show no homeworks message
      await waitForText(instance, "No homeworks found");

      instance.unmount();
    });
  });
});
