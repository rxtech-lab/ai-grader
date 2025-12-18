import { describe, it, expect, beforeEach, afterEach } from "bun:test";
import { render, cleanup } from "ink-testing-library";
import { mkdir, writeFile, rm } from "node:fs/promises";
import { join } from "node:path";
import { tmpdir } from "node:os";
import React from "react";
import { SimpleGrader } from "../simple-grader";
import { createInMemoryDb, type DB } from "../db";
import type { Homework } from "../schema";

// Strip ANSI escape codes from string for testing
const stripAnsi = (str: string) => str.replace(/\x1B\[[0-9;]*[a-zA-Z]/g, "");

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
    if (frame && stripAnsi(frame).includes(text)) return;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  throw new Error(
    `Timeout waiting for text: "${text}". Last frame: ${stripAnsi(
      instance.lastFrame() || ""
    )}`
  );
}

/**
 * Wait for a specific text to NOT appear in the last frame
 */
async function waitForTextGone(
  instance: ReturnType<typeof render>,
  text: string,
  timeout = 5000
): Promise<void> {
  const start = Date.now();
  while (Date.now() - start < timeout) {
    const frame = instance.lastFrame();
    if (frame && !stripAnsi(frame).includes(text)) return;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  throw new Error(
    `Timeout waiting for text to disappear: "${text}". Last frame: ${stripAnsi(
      instance.lastFrame() || ""
    )}`
  );
}

// Test directory for file system tests
let testDir: string;
let db: DB;

const createTestHomework = (): Homework => ({
  id: "test-hw-1",
  title: "Test Homework",
  description: "A test homework",
  totalPoints: 100,
  questions: [
    { title: "Question 1", description: "First question", totalPoints: 50 },
    { title: "Question 2", description: "Second question", totalPoints: 50 },
  ],
});

describe("GradingContent Error Clearing", () => {
  beforeEach(async () => {
    // Create a unique temp directory for each test
    testDir = join(tmpdir(), `grading-content-test-${Date.now()}`);
    await mkdir(testDir, { recursive: true });

    // Create a valid spec file
    const validSpec = `
id: test-hw-1
title: Test Homework
description: A test homework
totalPoints: 100
questions:
  - title: Question 1
    description: First question
    totalPoints: 50
  - title: Question 2
    description: Second question
    totalPoints: 50
`;
    await writeFile(join(testDir, "homework.yaml"), validSpec);

    // Create a valid submissions folder with a submission file
    const submissionsDir = join(testDir, "submissions");
    await mkdir(submissionsDir, { recursive: true });
    await writeFile(
      join(submissionsDir, "Alice_student-1.pdf"),
      "fake pdf content"
    );

    // Create in-memory DB
    db = createInMemoryDb() as any as DB;
  });

  afterEach(async () => {
    cleanup();
    await rm(testDir, { recursive: true, force: true });
  });

  describe("Spec input error clearing", () => {
    it("should clear error when valid path is entered after invalid path", async () => {
      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "grade",
        })
      );

      // Wait for spec input prompt
      await waitForText(instance, "Homework spec path");

      // Type non-existent path
      instance.stdin.write("/nonexistent/path/spec.yaml");
      await new Promise((resolve) => setTimeout(resolve, 100));

      // Press Enter to submit
      instance.stdin.write("\r");

      // Wait for error to appear
      await waitForText(instance, "Failed to load spec", 5000);

      // Verify error is shown
      const frameWithError = stripAnsi(instance.lastFrame() || "");
      expect(frameWithError).toContain("Failed to load spec");

      // Now type a valid path (input is auto-cleared after submission)
      const validSpecPath = join(testDir, "homework.yaml");
      instance.stdin.write(validSpecPath);
      await new Promise((resolve) => setTimeout(resolve, 100));

      // Press Enter to submit
      instance.stdin.write("\r");

      // Wait for error to disappear (should move to folder input)
      await waitForTextGone(instance, "Failed to load spec", 5000);

      // Verify we moved to folder input (error is gone)
      const frameAfterValid = stripAnsi(instance.lastFrame() || "");
      expect(frameAfterValid).not.toContain("Failed to load spec");

      instance.unmount();
    });
  });

  describe("Folder input error clearing", () => {
    it("should clear error when valid folder is entered after invalid folder", async () => {
      const homework = createTestHomework();

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "grade",
          initialHomework: homework,
        })
      );

      // Wait for folder input prompt
      await waitForText(instance, "Submissions folder");

      // Type non-existent folder
      instance.stdin.write("/nonexistent/folder");
      await new Promise((resolve) => setTimeout(resolve, 100));

      // Press Enter to submit
      instance.stdin.write("\r");

      // Wait for error to appear
      await waitForText(instance, "Failed to load submissions", 5000);

      // Verify error is shown
      const frameWithError = stripAnsi(instance.lastFrame() || "");
      expect(frameWithError).toContain("Failed to load submissions");

      // Now type a valid folder (input is auto-cleared after submission)
      const validSubmissionsPath = join(testDir, "submissions");
      instance.stdin.write(validSubmissionsPath);
      await new Promise((resolve) => setTimeout(resolve, 100));

      // Press Enter to submit
      instance.stdin.write("\r");

      // Wait for error to disappear (should move to confirm_grade)
      await waitForTextGone(instance, "Failed to load submissions", 5000);

      // Verify error is gone
      const frameAfterValid = stripAnsi(instance.lastFrame() || "");
      expect(frameAfterValid).not.toContain("Failed to load submissions");

      instance.unmount();
    });

    it("should clear 'No submissions found' error when valid folder is entered", async () => {
      const homework = createTestHomework();

      // Create an empty submissions folder
      const emptySubmissionsDir = join(testDir, "empty-submissions");
      await mkdir(emptySubmissionsDir, { recursive: true });

      const instance = render(
        React.createElement(SimpleGrader, {
          db,
          skipSandbox: true,
          initialMode: "grade",
          initialHomework: homework,
        })
      );

      // Wait for folder input prompt
      await waitForText(instance, "Submissions folder");

      // Type empty folder
      instance.stdin.write(emptySubmissionsDir);
      await new Promise((resolve) => setTimeout(resolve, 100));

      // Press Enter to submit
      instance.stdin.write("\r");

      // Wait for error to appear
      await waitForText(instance, "No submissions found", 5000);

      // Verify error is shown
      const frameWithError = stripAnsi(instance.lastFrame() || "");
      expect(frameWithError).toContain("No submissions found");

      // Now type a valid folder with submissions (input is auto-cleared after submission)
      const validSubmissionsPath = join(testDir, "submissions");
      instance.stdin.write(validSubmissionsPath);
      await new Promise((resolve) => setTimeout(resolve, 100));

      // Press Enter to submit
      instance.stdin.write("\r");

      // Wait for error to disappear
      await waitForTextGone(instance, "No submissions found", 5000);

      // Verify error is gone
      const frameAfterValid = stripAnsi(instance.lastFrame() || "");
      expect(frameAfterValid).not.toContain("No submissions found");

      instance.unmount();
    });
  });
});
