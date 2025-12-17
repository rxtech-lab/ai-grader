import { describe, it, expect, beforeEach } from "vitest";
import { createInMemoryDb, type DB } from "./index";
import * as queries from "./queries";
import type { Homework, Student } from "../schema";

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

const createTestStudent = (id: string = "student-1"): Student => ({
  studentId: id,
  name: `Test Student ${id}`,
  gradePerQuestion: [],
  totalGrade: 0,
});

describe("Database Queries", () => {
  let db: DB;

  beforeEach(() => {
    db = createInMemoryDb() as any as DB;
  });

  // ============================================================================
  // STUDENTS CRUD
  // ============================================================================
  describe("Students CRUD", () => {
    it("should create a student", async () => {
      const student = await queries.createStudent(db, "s1", "John Doe");
      expect(student.studentId).toBe("s1");
      expect(student.name).toBe("John Doe");
    });

    it("should get a student by ID", async () => {
      await queries.createStudent(db, "s1", "John Doe");
      const student = await queries.getStudent(db, "s1");
      expect(student).toBeDefined();
      expect(student?.name).toBe("John Doe");
    });

    it("should return undefined for non-existent student", async () => {
      const student = await queries.getStudent(db, "non-existent");
      expect(student).toBeUndefined();
    });

    it("should get all students", async () => {
      await queries.createStudent(db, "s1", "John Doe");
      await queries.createStudent(db, "s2", "Jane Doe");
      const students = await queries.getAllStudents(db);
      expect(students).toHaveLength(2);
    });

    it("should update a student", async () => {
      await queries.createStudent(db, "s1", "John Doe");
      const updated = await queries.updateStudent(db, "s1", { name: "John Smith" });
      expect(updated?.name).toBe("John Smith");
    });

    it("should delete a student", async () => {
      await queries.createStudent(db, "s1", "John Doe");
      const deleted = await queries.deleteStudent(db, "s1");
      expect(deleted?.studentId).toBe("s1");
      expect(await queries.getStudent(db, "s1")).toBeUndefined();
    });

    it("should upsert a student (insert)", async () => {
      const student = await queries.upsertStudent(db, "s1", "John Doe");
      expect(student.studentId).toBe("s1");
      expect(student.name).toBe("John Doe");
    });

    it("should upsert a student (update)", async () => {
      await queries.createStudent(db, "s1", "John Doe");
      const student = await queries.upsertStudent(db, "s1", "John Smith");
      expect(student.name).toBe("John Smith");
      expect(await queries.getAllStudents(db)).toHaveLength(1);
    });
  });

  // ============================================================================
  // HOMEWORKS CRUD
  // ============================================================================
  describe("Homeworks CRUD", () => {
    it("should create a homework with questions", async () => {
      const spec = createTestHomework();
      const homework = await queries.createHomework(db, spec);

      expect(homework.id).toBe(spec.id);
      expect(homework.title).toBe(spec.title);
      expect(homework.totalPoints).toBe(spec.totalPoints);

      // Check questions were created
      const questions = await queries.getQuestionsByHomework(db, spec.id);
      expect(questions).toHaveLength(3);
      expect(questions[0]?.possibleScore).toBe(30);
      expect(questions[1]?.possibleScore).toBe(40);
      expect(questions[2]?.possibleScore).toBe(30);
    });

    it("should get a homework by ID", async () => {
      const spec = createTestHomework();
      await queries.createHomework(db, spec);

      const homework = await queries.getHomework(db, spec.id);
      expect(homework).toBeDefined();
      expect(homework?.spec).toEqual(spec);
    });

    it("should get all homeworks", async () => {
      const spec1 = createTestHomework();
      const spec2 = { ...createTestHomework(), id: "test-homework-2" };
      await queries.createHomework(db, spec1);
      await queries.createHomework(db, spec2);

      const homeworks = await queries.getAllHomeworks(db);
      expect(homeworks).toHaveLength(2);
    });

    it("should delete a homework with cascade", async () => {
      const spec = createTestHomework();
      await queries.createHomework(db, spec);

      await queries.deleteHomework(db, spec.id);
      expect(await queries.getHomework(db, spec.id)).toBeUndefined();
      expect(await queries.getQuestionsByHomework(db, spec.id)).toHaveLength(0);
    });

    it("should upsert a homework (insert)", async () => {
      const spec = createTestHomework();
      const homework = await queries.upsertHomework(db, spec);
      expect(homework.id).toBe(spec.id);
    });

    it("should upsert a homework (update)", async () => {
      const spec = createTestHomework();
      await queries.createHomework(db, spec);

      const updatedSpec = { ...spec, title: "Updated Title" };
      const homework = await queries.upsertHomework(db, updatedSpec);

      expect(homework.title).toBe("Updated Title");
      expect(await queries.getAllHomeworks(db)).toHaveLength(1);
    });
  });

  // ============================================================================
  // QUESTIONS CRUD
  // ============================================================================
  describe("Questions CRUD", () => {
    beforeEach(async () => {
      await queries.createHomework(db, createTestHomework());
    });

    it("should get question by ID", async () => {
      const questions = await queries.getQuestionsByHomework(db, "test-homework-1");
      const question = await queries.getQuestion(db, questions[0]!.id);
      expect(question).toBeDefined();
      expect(question?.title).toBe("Question 1");
    });

    it("should get question by homework and index", async () => {
      const question = await queries.getQuestionByHomeworkAndIndex(
        db,
        "test-homework-1",
        1
      );
      expect(question).toBeDefined();
      expect(question?.title).toBe("Question 2");
    });

    it("should update a question", async () => {
      const questions = await queries.getQuestionsByHomework(db, "test-homework-1");
      const updated = await queries.updateQuestion(db, questions[0]!.id, {
        title: "Updated Question 1",
      });
      expect(updated?.title).toBe("Updated Question 1");
    });

    it("should delete a question", async () => {
      const questions = await queries.getQuestionsByHomework(db, "test-homework-1");
      await queries.deleteQuestion(db, questions[0]!.id);
      expect(
        await queries.getQuestionsByHomework(db, "test-homework-1")
      ).toHaveLength(2);
    });
  });

  // ============================================================================
  // GRADED QUESTIONS CRUD
  // ============================================================================
  describe("Graded Questions CRUD", () => {
    beforeEach(async () => {
      await queries.createHomework(db, createTestHomework());
      await queries.createStudent(db, "s1", "John Doe");
    });

    it("should create a graded question", async () => {
      const questions = await queries.getQuestionsByHomework(db, "test-homework-1");
      const gq = await queries.createGradedQuestion(
        db,
        "s1",
        questions[0]!.id,
        25,
        "Good job"
      );
      expect(gq.score).toBe(25);
      expect(gq.feedback).toBe("Good job");
    });

    it("should create graded question with default score 0", async () => {
      const questions = await queries.getQuestionsByHomework(db, "test-homework-1");
      const gq = await queries.createGradedQuestion(db, "s1", questions[0]!.id);
      expect(gq.score).toBe(0);
      expect(gq.feedback).toBe("");
    });

    it("should get graded question by ID", async () => {
      const questions = await queries.getQuestionsByHomework(db, "test-homework-1");
      const created = await queries.createGradedQuestion(db, "s1", questions[0]!.id);
      const gq = await queries.getGradedQuestion(db, created.id);
      expect(gq).toBeDefined();
    });

    it("should get graded questions by student", async () => {
      const questions = await queries.getQuestionsByHomework(db, "test-homework-1");
      await queries.createGradedQuestion(db, "s1", questions[0]!.id);
      await queries.createGradedQuestion(db, "s1", questions[1]!.id);

      const gqs = await queries.getGradedQuestionsByStudent(db, "s1");
      expect(gqs).toHaveLength(2);
    });

    it("should get graded question by student and question", async () => {
      const questions = await queries.getQuestionsByHomework(db, "test-homework-1");
      await queries.createGradedQuestion(db, "s1", questions[0]!.id, 25, "Nice");

      const gq = await queries.getGradedQuestionByStudentAndQuestion(
        db,
        "s1",
        questions[0]!.id
      );
      expect(gq?.score).toBe(25);
    });

    it("should update a graded question", async () => {
      const questions = await queries.getQuestionsByHomework(db, "test-homework-1");
      const created = await queries.createGradedQuestion(db, "s1", questions[0]!.id);

      const updated = await queries.updateGradedQuestion(db, created.id, {
        score: 30,
        feedback: "Excellent!",
      });
      expect(updated?.score).toBe(30);
      expect(updated?.feedback).toBe("Excellent!");
    });

    it("should delete a graded question", async () => {
      const questions = await queries.getQuestionsByHomework(db, "test-homework-1");
      const created = await queries.createGradedQuestion(db, "s1", questions[0]!.id);

      await queries.deleteGradedQuestion(db, created.id);
      expect(await queries.getGradedQuestion(db, created.id)).toBeUndefined();
    });
  });

  // ============================================================================
  // CONTRACTS CRUD
  // ============================================================================
  describe("Contracts CRUD", () => {
    let gradedQuestionId: number;

    beforeEach(async () => {
      await queries.createHomework(db, createTestHomework());
      await queries.createStudent(db, "s1", "John Doe");
      const questions = await queries.getQuestionsByHomework(db, "test-homework-1");
      const gq = await queries.createGradedQuestion(db, "s1", questions[0]!.id);
      gradedQuestionId = gq.id;
    });

    it("should create a contract", async () => {
      const contract = await queries.createContract(
        db,
        gradedQuestionId,
        "0x123",
        '["abi"]'
      );
      expect(contract.address).toBe("0x123");
      expect(contract.abi).toBe('["abi"]');
    });

    it("should get contract by ID", async () => {
      const created = await queries.createContract(
        db,
        gradedQuestionId,
        "0x123",
        '["abi"]'
      );
      const contract = await queries.getContract(db, created.id);
      expect(contract).toBeDefined();
    });

    it("should get contracts by graded question", async () => {
      await queries.createContract(db, gradedQuestionId, "0x123", '["abi1"]');
      await queries.createContract(db, gradedQuestionId, "0x456", '["abi2"]');

      const contracts = await queries.getContractsByGradedQuestion(
        db,
        gradedQuestionId
      );
      expect(contracts).toHaveLength(2);
    });

    it("should update a contract", async () => {
      const created = await queries.createContract(
        db,
        gradedQuestionId,
        "0x123",
        '["abi"]'
      );
      const updated = await queries.updateContract(db, created.id, {
        address: "0x789",
      });
      expect(updated?.address).toBe("0x789");
    });

    it("should delete a contract", async () => {
      const created = await queries.createContract(
        db,
        gradedQuestionId,
        "0x123",
        '["abi"]'
      );
      await queries.deleteContract(db, created.id);
      expect(await queries.getContract(db, created.id)).toBeUndefined();
    });
  });

  // ============================================================================
  // COMPOSITE QUERIES
  // ============================================================================
  describe("Composite Queries", () => {
    describe("createQuestionsForStudent", () => {
      it("should create graded questions for a student with score=0", async () => {
        const homework = createTestHomework();
        const student = createTestStudent();

        await queries.upsertHomework(db, homework);
        const gqs = await queries.createQuestionsForStudent(db, homework, student);

        expect(gqs).toHaveLength(3);
        expect(gqs.every((gq) => gq.score === 0)).toBe(true);
      });

      it("should not duplicate graded questions if called twice", async () => {
        const homework = createTestHomework();
        const student = createTestStudent();

        await queries.upsertHomework(db, homework);
        await queries.createQuestionsForStudent(db, homework, student);
        await queries.createQuestionsForStudent(db, homework, student);

        const gqs = await queries.getGradedQuestionsByStudent(db, student.studentId);
        expect(gqs).toHaveLength(3);
      });

      it("should create the student if not exists", async () => {
        const homework = createTestHomework();
        const student = createTestStudent("new-student");

        await queries.upsertHomework(db, homework);
        await queries.createQuestionsForStudent(db, homework, student);

        const dbStudent = await queries.getStudent(db, "new-student");
        expect(dbStudent).toBeDefined();
        expect(dbStudent?.name).toBe("Test Student new-student");
      });
    });

    describe("getStudentsWithGrades", () => {
      it("should return students with their grades", async () => {
        const homework = createTestHomework();
        await queries.upsertHomework(db, homework);

        const student1 = createTestStudent("s1");
        const student2 = createTestStudent("s2");

        await queries.createQuestionsForStudent(db, homework, student1);
        await queries.createQuestionsForStudent(db, homework, student2);

        // Update some grades
        await queries.updateGrade(db, "s1", 0, homework.id, 25, "Good");
        await queries.updateGrade(db, "s1", 1, homework.id, 35, "Great");

        const studentsWithGrades = await queries.getStudentsWithGrades(db, homework.id);
        expect(studentsWithGrades).toHaveLength(2);

        const s1 = studentsWithGrades.find(
          (s) => s.student.studentId === "s1"
        );
        expect(s1?.grades).toHaveLength(3);
      });
    });

    describe("updateGrade", () => {
      it("should update grade by student and question index", async () => {
        const homework = createTestHomework();
        const student = createTestStudent();

        await queries.upsertHomework(db, homework);
        await queries.createQuestionsForStudent(db, homework, student);

        const updated = await queries.updateGrade(
          db,
          student.studentId,
          0,
          homework.id,
          28,
          "Well done"
        );

        expect(updated?.score).toBe(28);
        expect(updated?.feedback).toBe("Well done");
      });

      it("should throw error for invalid question index", async () => {
        const homework = createTestHomework();
        const student = createTestStudent();

        await queries.upsertHomework(db, homework);
        await queries.createQuestionsForStudent(db, homework, student);

        await expect(
          queries.updateGrade(db, student.studentId, 99, homework.id, 10, "")
        ).rejects.toThrow();
      });
    });

    describe("getStudentGrades", () => {
      it("should return all grades for a student on a homework", async () => {
        const homework = createTestHomework();
        const student = createTestStudent();

        await queries.upsertHomework(db, homework);
        await queries.createQuestionsForStudent(db, homework, student);

        const grades = await queries.getStudentGrades(db, student.studentId, homework.id);
        expect(grades).toHaveLength(3);
        expect(grades[0]?.question.index).toBe(0);
        expect(grades[1]?.question.index).toBe(1);
        expect(grades[2]?.question.index).toBe(2);
      });
    });

    describe("calculateStudentTotalScore", () => {
      it("should calculate total score correctly", async () => {
        const homework = createTestHomework();
        const student = createTestStudent();

        await queries.upsertHomework(db, homework);
        await queries.createQuestionsForStudent(db, homework, student);

        // Set grades: 25/30, 35/40, 20/30 = 80/100
        await queries.updateGrade(db, student.studentId, 0, homework.id, 25, "");
        await queries.updateGrade(db, student.studentId, 1, homework.id, 35, "");
        await queries.updateGrade(db, student.studentId, 2, homework.id, 20, "");

        const total = await queries.calculateStudentTotalScore(
          db,
          student.studentId,
          homework.id
        );

        // (80/100) * 100 = 80
        expect(total).toBe(80);
      });

      it("should return 0 for student with no grades", async () => {
        const homework = createTestHomework();
        await queries.upsertHomework(db, homework);
        await queries.createStudent(db, "s1", "John");

        const total = await queries.calculateStudentTotalScore(db, "s1", homework.id);
        expect(total).toBe(0);
      });
    });

    describe("calculateAllStudentsTotalScores", () => {
      it("should calculate totals for all students", async () => {
        const homework = createTestHomework();
        await queries.upsertHomework(db, homework);

        const student1 = createTestStudent("s1");
        const student2 = createTestStudent("s2");

        await queries.createQuestionsForStudent(db, homework, student1);
        await queries.createQuestionsForStudent(db, homework, student2);

        // Student 1: 25/30, 35/40, 20/30 = 80/100 -> 80
        await queries.updateGrade(db, "s1", 0, homework.id, 25, "");
        await queries.updateGrade(db, "s1", 1, homework.id, 35, "");
        await queries.updateGrade(db, "s1", 2, homework.id, 20, "");

        // Student 2: 30/30, 40/40, 30/30 = 100/100 -> 100
        await queries.updateGrade(db, "s2", 0, homework.id, 30, "");
        await queries.updateGrade(db, "s2", 1, homework.id, 40, "");
        await queries.updateGrade(db, "s2", 2, homework.id, 30, "");

        const totals = await queries.calculateAllStudentsTotalScores(db, homework.id);
        expect(totals).toHaveLength(2);

        const s1Total = totals.find((t) => t.student.studentId === "s1");
        const s2Total = totals.find((t) => t.student.studentId === "s2");

        expect(s1Total?.totalScore).toBe(80);
        expect(s2Total?.totalScore).toBe(100);
      });
    });

    describe("isAllQuestionsGraded", () => {
      it("should return false when no questions have been graded", async () => {
        const homework = createTestHomework();
        const student = createTestStudent();

        await queries.upsertHomework(db, homework);
        await queries.createQuestionsForStudent(db, homework, student);

        const result = await queries.isAllQuestionsGraded(
          db,
          student.studentId,
          homework.id
        );
        expect(result).toBe(false);
      });

      it("should return false when only some questions are graded", async () => {
        const homework = createTestHomework();
        const student = createTestStudent();

        await queries.upsertHomework(db, homework);
        await queries.createQuestionsForStudent(db, homework, student);

        // Grade only 2 out of 3 questions
        await queries.updateGrade(db, student.studentId, 0, homework.id, 25, "Good");
        await queries.updateGrade(db, student.studentId, 1, homework.id, 35, "Great");

        const result = await queries.isAllQuestionsGraded(
          db,
          student.studentId,
          homework.id
        );
        expect(result).toBe(false);
      });

      it("should return true when all questions are graded", async () => {
        const homework = createTestHomework();
        const student = createTestStudent();

        await queries.upsertHomework(db, homework);
        await queries.createQuestionsForStudent(db, homework, student);

        // Grade all 3 questions
        await queries.updateGrade(db, student.studentId, 0, homework.id, 25, "Good");
        await queries.updateGrade(db, student.studentId, 1, homework.id, 35, "Great");
        await queries.updateGrade(db, student.studentId, 2, homework.id, 30, "Perfect");

        const result = await queries.isAllQuestionsGraded(
          db,
          student.studentId,
          homework.id
        );
        expect(result).toBe(true);
      });

      it("should return false for non-existent homework", async () => {
        const result = await queries.isAllQuestionsGraded(
          db,
          "some-student",
          "non-existent-homework"
        );
        expect(result).toBe(false);
      });

      it("should return false for student with no graded questions record", async () => {
        const homework = createTestHomework();
        await queries.upsertHomework(db, homework);

        const result = await queries.isAllQuestionsGraded(
          db,
          "non-existent-student",
          homework.id
        );
        expect(result).toBe(false);
      });
    });
  });

  // ============================================================================
  // CONTRACT/ABI QUERIES
  // ============================================================================
  describe("Contract/ABI Queries", () => {
    let gradedQuestionId: number;

    beforeEach(async () => {
      const homework = createTestHomework();
      const student = createTestStudent();
      await queries.upsertHomework(db, homework);
      const gqs = await queries.createQuestionsForStudent(db, homework, student);
      gradedQuestionId = gqs[0]!.id;
    });

    describe("saveContract", () => {
      it("should save a contract", async () => {
        const contract = await queries.saveContract(
          db,
          gradedQuestionId,
          "0xABC",
          '{"abi": true}'
        );
        expect(contract.address).toBe("0xABC");
        expect(contract.abi).toBe('{"abi": true}');
      });
    });

    describe("getLatestContract", () => {
      it("should return the most recent contract", async () => {
        await queries.saveContract(db, gradedQuestionId, "0x111", '["first"]');
        await queries.saveContract(db, gradedQuestionId, "0x222", '["second"]');
        await queries.saveContract(db, gradedQuestionId, "0x333", '["third"]');

        const latest = await queries.getLatestContract(db, gradedQuestionId);
        expect(latest?.address).toBe("0x333");
      });

      it("should return undefined if no contracts", async () => {
        const latest = await queries.getLatestContract(db, gradedQuestionId);
        expect(latest).toBeUndefined();
      });
    });

    describe("getContractAbi", () => {
      it("should return ABI from latest contract", async () => {
        await queries.saveContract(db, gradedQuestionId, "0x111", '["first"]');
        await queries.saveContract(db, gradedQuestionId, "0x222", '["second"]');

        const abi = await queries.getContractAbi(db, gradedQuestionId);
        expect(abi).toBe('["second"]');
      });

      it("should return null if no contracts", async () => {
        const abi = await queries.getContractAbi(db, gradedQuestionId);
        expect(abi).toBeNull();
      });
    });

    describe("getLatestContractAddress", () => {
      it("should return address from latest contract", async () => {
        await queries.saveContract(db, gradedQuestionId, "0x111", '["first"]');
        await queries.saveContract(db, gradedQuestionId, "0x222", '["second"]');

        const address = await queries.getLatestContractAddress(db, gradedQuestionId);
        expect(address).toBe("0x222");
      });
    });
  });
});
