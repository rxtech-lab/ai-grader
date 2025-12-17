import { describe, it, expect, beforeEach } from "bun:test";
import {
  createInMemoryDb,
  saveGrade,
  getGradedStudents,
  ensureHomework,
  type DB,
} from "./writer";
import type { GradeQuestion, Homework, Student } from "../schema";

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

const createHomework = (): Homework => ({
  id: "hw-test-001",
  title: "Test Homework",
  description: "A test homework",
  totalPoints: 100,
  questions: [
    { title: "Q1", description: "Question 1", totalPoints: 50 },
    { title: "Q2", description: "Question 2", totalPoints: 50 },
  ],
});

describe("saveGrade", () => {
  let db: DB;
  let homework: Homework;

  beforeEach(async () => {
    db = createInMemoryDb() as any as DB;
    homework = createHomework();
    await ensureHomework(db, homework);
  });

  it("should save a new student grade", async () => {
    const student = createStudent(
      "John Doe",
      "12345",
      [
        { index: 0, score: 90, feedback: "Good" },
        { index: 1, score: 85, feedback: "Good" },
      ],
      87.5 // (90+85)/100 * 100
    );

    await saveGrade(db, student, homework);

    const students = await getGradedStudents(db, homework.id);
    expect(students).toHaveLength(1);
    const saved = students[0]!;
    expect(saved.name).toBe("John Doe");
    expect(saved.studentId).toBe("12345");
    expect(saved.gradePerQuestion).toHaveLength(2);
    expect(saved.gradePerQuestion[0]!.score).toBe(90);
    expect(saved.gradePerQuestion[1]!.score).toBe(85);
  });

  it("should update existing student grade", async () => {
    const student = createStudent(
      "John Doe",
      "12345",
      [
        { index: 0, score: 80, feedback: "OK" },
        { index: 1, score: 75, feedback: "OK" },
      ],
      77.5
    );

    await saveGrade(db, student, homework);

    const updatedStudent = createStudent(
      "John Doe",
      "12345",
      [
        { index: 0, score: 95, feedback: "Excellent" },
        { index: 1, score: 90, feedback: "Great" },
      ],
      92.5
    );

    await saveGrade(db, updatedStudent, homework);

    const students = await getGradedStudents(db, homework.id);
    expect(students).toHaveLength(1);
    const saved = students[0]!;
    expect(saved.gradePerQuestion[0]!.score).toBe(95);
    expect(saved.gradePerQuestion[0]!.feedback).toBe("Excellent");
  });

  it("should save multiple students", async () => {
    const student1 = createStudent(
      "John Doe",
      "12345",
      [
        { index: 0, score: 90, feedback: "Good" },
        { index: 1, score: 85, feedback: "Good" },
      ],
      87.5
    );

    const student2 = createStudent(
      "Jane Smith",
      "67890",
      [
        { index: 0, score: 95, feedback: "Excellent" },
        { index: 1, score: 80, feedback: "Good" },
      ],
      87.5
    );

    await saveGrade(db, student1, homework);
    await saveGrade(db, student2, homework);

    const students = await getGradedStudents(db, homework.id);
    expect(students).toHaveLength(2);
  });

  it("should handle student with name containing special characters", async () => {
    const student = createStudent(
      "Doe, John",
      "12345",
      [
        { index: 0, score: 90, feedback: "Good" },
        { index: 1, score: 85, feedback: "Good" },
      ],
      87.5
    );

    await saveGrade(db, student, homework);

    const students = await getGradedStudents(db, homework.id);
    expect(students).toHaveLength(1);
    expect(students[0]!.name).toBe("Doe, John");
  });

  it("should handle student with name containing quotes", async () => {
    const student = createStudent(
      'John "JD" Doe',
      "12345",
      [
        { index: 0, score: 90, feedback: "Good" },
        { index: 1, score: 85, feedback: "Good" },
      ],
      87.5
    );

    await saveGrade(db, student, homework);

    const students = await getGradedStudents(db, homework.id);
    expect(students).toHaveLength(1);
    expect(students[0]!.name).toBe('John "JD" Doe');
  });
});

describe("getGradedStudents", () => {
  let db: DB;
  let homework: Homework;

  beforeEach(async () => {
    db = createInMemoryDb() as any as DB;
    homework = createHomework();
    await ensureHomework(db, homework);
  });

  it("should return empty array for empty database", async () => {
    const students = await getGradedStudents(db, homework.id);
    expect(students).toHaveLength(0);
  });

  it("should return students with grades", async () => {
    const student1 = createStudent(
      "Alice Brown",
      "22222",
      [
        { index: 0, score: 85, feedback: "Good" },
        { index: 1, score: 90, feedback: "Great" },
      ],
      87.5
    );

    const student2 = createStudent(
      "Zack Wilson",
      "11111",
      [
        { index: 0, score: 90, feedback: "Good" },
        { index: 1, score: 80, feedback: "OK" },
      ],
      85
    );

    await saveGrade(db, student1, homework);
    await saveGrade(db, student2, homework);

    const students = await getGradedStudents(db, homework.id);
    expect(students).toHaveLength(2);
    // Check that both students are returned
    const names = students.map((s) => s.name).sort();
    expect(names).toEqual(["Alice Brown", "Zack Wilson"]);
  });
});
