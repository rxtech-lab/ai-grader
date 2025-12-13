import { beforeEach, describe, expect, test } from "bun:test";
import {
  clearProgress,
  createInitialProgress,
  isStudentGraded,
  loadProgress,
  markStudentAsGraded,
  saveProgress,
} from "./progress";

describe("progress", () => {
  const testFolderPath = "/tmp/grader-test-" + Date.now();

  beforeEach(async () => {
    // Clean up test folder before each test
    await Bun.$`rm -rf ${testFolderPath}`.quiet();
    await Bun.$`mkdir -p ${testFolderPath}`.quiet();
  });

  test("createInitialProgress creates valid progress object", () => {
    const progress = createInitialProgress(
      "/path/to/homework.json",
      testFolderPath,
      "grades.csv",
      "auto"
    );

    expect(progress.homeworkSpecPath).toBe("/path/to/homework.json");
    expect(progress.folderPath).toBe(testFolderPath);
    expect(progress.outputCsv).toBe("grades.csv");
    expect(progress.mode).toBe("auto");
    expect(progress.gradedStudentIds).toEqual([]);
    expect(progress.lastUpdated).toBeDefined();
  });

  test("saveProgress and loadProgress round-trip", async () => {
    const progress = createInitialProgress(
      "/path/to/homework.json",
      testFolderPath,
      "grades.csv",
      "manual"
    );

    await saveProgress(progress);
    const loaded = await loadProgress(testFolderPath);

    expect(loaded).not.toBeNull();
    expect(loaded!.homeworkSpecPath).toBe(progress.homeworkSpecPath);
    expect(loaded!.folderPath).toBe(progress.folderPath);
    expect(loaded!.outputCsv).toBe(progress.outputCsv);
    expect(loaded!.mode).toBe(progress.mode);
    expect(loaded!.gradedStudentIds).toEqual(progress.gradedStudentIds);
  });

  test("loadProgress returns null when no progress file exists", async () => {
    const loaded = await loadProgress(testFolderPath);
    expect(loaded).toBeNull();
  });

  test("clearProgress removes progress file", async () => {
    const progress = createInitialProgress(
      "/path/to/homework.json",
      testFolderPath,
      "grades.csv",
      "auto"
    );

    await saveProgress(progress);
    expect(await loadProgress(testFolderPath)).not.toBeNull();

    await clearProgress(testFolderPath);
    expect(await loadProgress(testFolderPath)).toBeNull();
  });

  test("isStudentGraded returns false for null progress", () => {
    expect(isStudentGraded(null, "12345")).toBe(false);
  });

  test("isStudentGraded returns false for non-graded student", () => {
    const progress = createInitialProgress(
      "/path/to/homework.json",
      testFolderPath,
      "grades.csv",
      "auto"
    );
    progress.gradedStudentIds = ["11111", "22222"];

    expect(isStudentGraded(progress, "33333")).toBe(false);
  });

  test("isStudentGraded returns true for graded student", () => {
    const progress = createInitialProgress(
      "/path/to/homework.json",
      testFolderPath,
      "grades.csv",
      "auto"
    );
    progress.gradedStudentIds = ["11111", "22222"];

    expect(isStudentGraded(progress, "22222")).toBe(true);
  });

  test("markStudentAsGraded adds student ID and saves", async () => {
    const progress = createInitialProgress(
      "/path/to/homework.json",
      testFolderPath,
      "grades.csv",
      "auto"
    );
    await saveProgress(progress);

    const updated = await markStudentAsGraded(progress, "12345");

    expect(updated.gradedStudentIds).toContain("12345");

    // Verify persistence
    const loaded = await loadProgress(testFolderPath);
    expect(loaded!.gradedStudentIds).toContain("12345");
  });
});

describe("gradeSubmission", () => {
  test("gradeSubmission yields start event first", async () => {
    // This test verifies the structure of the gradeSubmission async iterator
    // In a real test, we would mock the AI model
    // For now, we just verify the module exports correctly
    const { gradeSubmission } = await import("./grader");
    expect(typeof gradeSubmission).toBe("function");
  });

  test("generalPrompt is exported and contains grading instructions", async () => {
    const { generalPrompt } = await import("./grader");
    expect(generalPrompt).toContain("expert grader");
    expect(generalPrompt).toContain("blockchain");
    expect(generalPrompt).toContain("Partial Credit Guidelines");
  });

  test("createGradingSandbox is exported", async () => {
    const { createGradingSandbox } = await import("./grader");
    expect(typeof createGradingSandbox).toBe("function");
  });
});
