import { describe, it, expect, afterEach } from "vitest";
import { exportCsv, appendCsv } from "./writer";
import type { GradeQuestion, Student } from "./schema";
import { unlink } from "node:fs/promises";

describe("exportCsv", () => {
  const createStudent = (
    name: string,
    studentId: string,
    gradePerQuestion: GradeQuestion[],
    totalGrade: number
  ): Student => ({
    name,
    studentId,
    gradePerQuestion: gradePerQuestion.map(({ index, score, feedback }) => ({
      index,
      score,
      feedback,
    })),
    totalGrade,
  });

  it("should export empty string for empty students array", () => {
    const result = exportCsv(false, []);
    expect(result).toBe("");
  });

  it("should export header only when writeHeader is true and no students", () => {
    const result = exportCsv(true, []);
    expect(result).toBe("Name,Student ID,Total Grade");
  });

  it("should export single student without header", () => {
    const students = [
      createStudent(
        "John Doe",
        "12345",
        [
          { index: 0, score: 90, feedback: "Good" },
          { index: 1, score: 85, feedback: "Good" },
        ],
        175
      ),
    ];
    const result = exportCsv(false, students);
    expect(result).toBe("John Doe,12345,90,85,175");
  });

  it("should export single student with header", () => {
    const students = [
      createStudent(
        "John Doe",
        "12345",
        [
          { index: 0, score: 90, feedback: "Good" },
          { index: 1, score: 85, feedback: "Good" },
        ],
        175
      ),
    ];
    const result = exportCsv(true, students);
    const lines = result.split("\n");
    expect(lines).toHaveLength(2);
    expect(lines[0]).toBe("Name,Student ID,Q1,Q2,Total Grade");
    expect(lines[1]).toBe("John Doe,12345,90,85,175");
  });

  it("should export multiple students", () => {
    const students = [
      createStudent(
        "John Doe",
        "12345",
        [
          { index: 0, score: 90, feedback: "Good" },
          { index: 1, score: 85, feedback: "Good" },
        ],
        175
      ),
      createStudent(
        "Jane Smith",
        "67890",
        [
          { index: 0, score: 95, feedback: "Good" },
          { index: 1, score: 80, feedback: "Good" },
        ],
        175
      ),
    ];
    const result = exportCsv(true, students);
    const lines = result.split("\n");
    expect(lines).toHaveLength(3);
    expect(lines[0]).toBe("Name,Student ID,Q1,Q2,Total Grade");
    expect(lines[1]).toBe("John Doe,12345,90,85,175");
    expect(lines[2]).toBe("Jane Smith,67890,95,80,175");
  });

  it("should handle students with different number of questions", () => {
    const students = [
      createStudent(
        "John Doe",
        "12345",
        [
          { index: 0, score: 90, feedback: "Good" },
          { index: 1, score: 85, feedback: "Good" },
          { index: 2, score: 75, feedback: "Good" },
        ],
        250
      ),
      createStudent(
        "Jane Smith",
        "67890",
        [{ index: 0, score: 95, feedback: "Good" }],
        95
      ),
    ];
    const result = exportCsv(true, students);
    const lines = result.split("\n");
    expect(lines[0]).toBe("Name,Student ID,Q1,Q2,Q3,Total Grade");
    expect(lines[1]).toBe("John Doe,12345,90,85,75,250");
    expect(lines[2]).toBe("Jane Smith,67890,95,,,95");
  });

  it("should escape values containing commas", () => {
    const students = [
      createStudent(
        "Doe, John",
        "12345",
        [{ index: 0, score: 90, feedback: "Good" }],
        90
      ),
    ];
    const result = exportCsv(false, students);
    expect(result).toBe('"Doe, John",12345,90,90');
  });

  it("should escape values containing double quotes", () => {
    const students = [
      createStudent(
        'John "JD" Doe',
        "12345",
        [{ index: 0, score: 90, feedback: "Good" }],
        90
      ),
    ];
    const result = exportCsv(false, students);
    expect(result).toBe('"John ""JD"" Doe",12345,90,90');
  });

  it("should escape values containing newlines", () => {
    const students = [
      createStudent(
        "John\nDoe",
        "12345",
        [{ index: 0, score: 90, feedback: "Good" }],
        90
      ),
    ];
    const result = exportCsv(false, students);
    expect(result).toBe('"John\nDoe",12345,90,90');
  });

  it("should handle student with no questions", () => {
    const students = [createStudent("John Doe", "12345", [], 0)];
    const result = exportCsv(true, students);
    const lines = result.split("\n");
    expect(lines[0]).toBe("Name,Student ID,Total Grade");
    expect(lines[1]).toBe("John Doe,12345,0");
  });
});

describe("appendCsv", () => {
  const testFilePath = "/tmp/test-append-csv.csv";

  afterEach(async () => {
    try {
      await unlink(testFilePath);
    } catch {
      // File may not exist, ignore
    }
  });

  it("should create a new file if it does not exist", async () => {
    const csv = "Name,Student ID,Total Grade";
    await appendCsv(testFilePath, csv);

    const file = Bun.file(testFilePath);
    const content = await file.text();
    expect(content).toBe(csv);
  });

  it("should append to existing file with newline separator", async () => {
    await Bun.write(testFilePath, "header1,header2");
    await appendCsv(testFilePath, "value1,value2");

    const file = Bun.file(testFilePath);
    const content = await file.text();
    expect(content).toBe("header1,header2\nvalue1,value2");
  });

  it("should append without extra newline if file ends with newline", async () => {
    await Bun.write(testFilePath, "header1,header2\n");
    await appendCsv(testFilePath, "value1,value2");

    const file = Bun.file(testFilePath);
    const content = await file.text();
    expect(content).toBe("header1,header2\nvalue1,value2");
  });

  it("should handle multiple appends", async () => {
    await appendCsv(testFilePath, "header1,header2");
    await appendCsv(testFilePath, "row1col1,row1col2");
    await appendCsv(testFilePath, "row2col1,row2col2");

    const file = Bun.file(testFilePath);
    const content = await file.text();
    expect(content).toBe(
      "header1,header2\nrow1col1,row1col2\nrow2col1,row2col2"
    );
  });
});
