import { describe, it, expect, afterEach } from "bun:test";
import { initializeGradesDb, saveGrade, getGradedStudents } from "./writer";
import type { GradeQuestion, Question, Student } from "./schema";
import { unlink } from "node:fs/promises";

const testDbPath = "/tmp/test-grades.db";

const createStudent = (
  name: string,
  studentId: string,
  gradePerQuestion: GradeQuestion[],
  totalGrade: number
): Student => ({
  name,
  studentId,
  gradePerQuestion,
  totalGrade,
});

const questions: Question[] = [
  { title: "Q1", description: "Question 1", totalPoints: 50 },
  { title: "Q2", description: "Question 2", totalPoints: 50 },
];

describe("initializeGradesDb", () => {
  afterEach(async () => {
    try {
      await unlink(testDbPath);
    } catch {
      // File may not exist, ignore
    }
  });

  it("should create a new database with tables", () => {
    initializeGradesDb(testDbPath);

    const file = Bun.file(testDbPath);
    expect(file.size).toBeGreaterThan(0);
  });

  it("should be idempotent (can be called multiple times)", () => {
    initializeGradesDb(testDbPath);
    initializeGradesDb(testDbPath);

    const file = Bun.file(testDbPath);
    expect(file.size).toBeGreaterThan(0);
  });
});

describe("saveGrade", () => {
  afterEach(async () => {
    try {
      await unlink(testDbPath);
    } catch {
      // File may not exist, ignore
    }
  });

  it("should save a new student grade", () => {
    initializeGradesDb(testDbPath);

    const student = createStudent(
      "John Doe",
      "12345",
      [
        { index: 0, score: 90, feedback: "Good" },
        { index: 1, score: 85, feedback: "Good" },
      ],
      175
    );

    saveGrade(student, questions, testDbPath);

    const students = getGradedStudents(testDbPath);
    expect(students).toHaveLength(1);
    const saved = students[0]!;
    expect(saved.name).toBe("John Doe");
    expect(saved.studentId).toBe("12345");
    expect(saved.totalGrade).toBe(175);
    expect(saved.gradePerQuestion).toHaveLength(2);
    expect(saved.gradePerQuestion[0]!.score).toBe(90);
    expect(saved.gradePerQuestion[1]!.score).toBe(85);
  });

  it("should update existing student grade", () => {
    initializeGradesDb(testDbPath);

    const student = createStudent(
      "John Doe",
      "12345",
      [
        { index: 0, score: 80, feedback: "OK" },
        { index: 1, score: 75, feedback: "OK" },
      ],
      155
    );

    saveGrade(student, questions, testDbPath);

    const updatedStudent = createStudent(
      "John Doe",
      "12345",
      [
        { index: 0, score: 95, feedback: "Excellent" },
        { index: 1, score: 90, feedback: "Great" },
      ],
      185
    );

    saveGrade(updatedStudent, questions, testDbPath);

    const students = getGradedStudents(testDbPath);
    expect(students).toHaveLength(1);
    const saved = students[0]!;
    expect(saved.totalGrade).toBe(185);
    expect(saved.gradePerQuestion[0]!.score).toBe(95);
    expect(saved.gradePerQuestion[0]!.feedback).toBe("Excellent");
  });

  it("should save multiple students", () => {
    initializeGradesDb(testDbPath);

    const student1 = createStudent(
      "John Doe",
      "12345",
      [
        { index: 0, score: 90, feedback: "Good" },
        { index: 1, score: 85, feedback: "Good" },
      ],
      175
    );

    const student2 = createStudent(
      "Jane Smith",
      "67890",
      [
        { index: 0, score: 95, feedback: "Excellent" },
        { index: 1, score: 80, feedback: "Good" },
      ],
      175
    );

    saveGrade(student1, questions, testDbPath);
    saveGrade(student2, questions, testDbPath);

    const students = getGradedStudents(testDbPath);
    expect(students).toHaveLength(2);
  });

  it("should handle student with name containing special characters", () => {
    initializeGradesDb(testDbPath);

    const student = createStudent(
      "Doe, John",
      "12345",
      [
        { index: 0, score: 90, feedback: "Good" },
        { index: 1, score: 85, feedback: "Good" },
      ],
      175
    );

    saveGrade(student, questions, testDbPath);

    const students = getGradedStudents(testDbPath);
    expect(students).toHaveLength(1);
    expect(students[0]!.name).toBe("Doe, John");
  });

  it("should handle student with name containing quotes", () => {
    initializeGradesDb(testDbPath);

    const student = createStudent(
      'John "JD" Doe',
      "12345",
      [
        { index: 0, score: 90, feedback: "Good" },
        { index: 1, score: 85, feedback: "Good" },
      ],
      175
    );

    saveGrade(student, questions, testDbPath);

    const students = getGradedStudents(testDbPath);
    expect(students).toHaveLength(1);
    expect(students[0]!.name).toBe('John "JD" Doe');
  });
});

describe("getGradedStudents", () => {
  afterEach(async () => {
    try {
      await unlink(testDbPath);
    } catch {
      // File may not exist, ignore
    }
  });

  it("should return empty array for empty database", () => {
    initializeGradesDb(testDbPath);

    const students = getGradedStudents(testDbPath);
    expect(students).toHaveLength(0);
  });

  it("should return students ordered by name", () => {
    initializeGradesDb(testDbPath);

    const studentZ = createStudent(
      "Zack Wilson",
      "11111",
      [{ index: 0, score: 90, feedback: "Good" }],
      90
    );

    const studentA = createStudent(
      "Alice Brown",
      "22222",
      [{ index: 0, score: 85, feedback: "Good" }],
      85
    );

    saveGrade(studentZ, [questions[0]!], testDbPath);
    saveGrade(studentA, [questions[0]!], testDbPath);

    const students = getGradedStudents(testDbPath);
    expect(students).toHaveLength(2);
    expect(students[0]!.name).toBe("Alice Brown");
    expect(students[1]!.name).toBe("Zack Wilson");
  });
});
