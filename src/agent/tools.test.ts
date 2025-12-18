import { describe, test, expect, beforeEach, spyOn } from "bun:test";
import { createInMemoryDb, type DB } from "../db";
import {
  executeGradeQuestion,
  executeCallContractFunction,
  type GradingContext,
} from "./tools";
import * as queries from "../db/queries";
import type { Homework } from "../schema";
import * as solidityModule from "./solidity";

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

const createTestStudent = () => ({
  studentId: "student-1",
  name: "Test Student",
  gradePerQuestion: [],
  totalGrade: 0,
});

describe("executeGradeQuestion", () => {
  let db: DB;
  let homework: Homework;
  let gradingContext: GradingContext;

  beforeEach(async () => {
    db = createInMemoryDb() as any as DB;

    homework = createTestHomework();
    const student = createTestStudent();

    // Setup homework and student in DB
    await queries.upsertHomework(db, homework);
    await queries.createQuestionsForStudent(db, homework, student);

    gradingContext = {
      db,
      studentId: student.studentId,
      questionIndex: 0,
      homeworkId: homework.id,
    };
  });

  test("should update grade in database with correct score and feedback", async () => {
    const result = await executeGradeQuestion(
      { index: 0, score: 25, feedback: "Good job!", action: "replace" },
      gradingContext,
      homework
    );

    // Verify DB was updated
    const grades = await queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(25);
    expect(q1Grade?.gradedQuestion.feedback).toBe("Good job!");
    expect(result).toContain("Question 0 graded successfully");
    expect(result).toContain("25/30");
  });

  test("should set gradedAt timestamp when grading", async () => {
    // Use second-level precision since SQLite stores timestamps in seconds
    const beforeGrading = Math.floor(Date.now() / 1000) * 1000;

    await executeGradeQuestion(
      { index: 0, score: 20, feedback: "Nice work", action: "replace" },
      gradingContext,
      homework
    );

    const grades = await queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.gradedAt).toBeDefined();
    expect(q1Grade?.gradedQuestion.gradedAt!.getTime()).toBeGreaterThanOrEqual(
      beforeGrading
    );
  });

  test("should throw error for invalid question index (negative)", async () => {
    await expect(
      executeGradeQuestion(
        { index: -1, score: 10, feedback: "test", action: "replace" },
        gradingContext,
        homework
      )
    ).rejects.toThrow("Invalid index: -1");
  });

  test("should throw error for invalid question index (out of bounds)", async () => {
    await expect(
      executeGradeQuestion(
        { index: 99, score: 10, feedback: "test", action: "replace" },
        gradingContext,
        homework
      )
    ).rejects.toThrow("Invalid index: 99");
  });

  test("should throw error when score exceeds max points", async () => {
    await expect(
      executeGradeQuestion(
        { index: 0, score: 50, feedback: "test", action: "replace" }, // max is 30
        gradingContext,
        homework
      )
    ).rejects.toThrow(
      "Score is greater than the total points available for the question: 50 > 30"
    );
  });

  test("should return success message with correct format", async () => {
    const result = await executeGradeQuestion(
      { index: 1, score: 35, feedback: "Well done", action: "replace" },
      gradingContext,
      homework
    );

    expect(result).toBe(
      "Question 1 graded successfully with score 35/40. Total graded questions: 1"
    );
  });

  test("should correctly count total graded questions", async () => {
    // Grade first question
    const result1 = await executeGradeQuestion(
      { index: 0, score: 25, feedback: "Q1 feedback", action: "replace" },
      gradingContext,
      homework
    );
    expect(result1).toContain("Total graded questions: 1");

    // Grade second question
    const result2 = await executeGradeQuestion(
      { index: 1, score: 35, feedback: "Q2 feedback", action: "replace" },
      gradingContext,
      homework
    );
    expect(result2).toContain("Total graded questions: 2");

    // Grade third question
    const result3 = await executeGradeQuestion(
      { index: 2, score: 28, feedback: "Q3 feedback", action: "replace" },
      gradingContext,
      homework
    );
    expect(result3).toContain("Total graded questions: 3");
  });

  test("should allow score of 0", async () => {
    const result = await executeGradeQuestion(
      { index: 0, score: 0, feedback: "No points earned", action: "replace" },
      gradingContext,
      homework
    );

    const grades = await queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(0);
    expect(result).toContain("0/30");
  });

  test("should allow max score", async () => {
    const result = await executeGradeQuestion(
      { index: 0, score: 30, feedback: "Perfect!", action: "replace" },
      gradingContext,
      homework
    );

    const grades = await queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(30);
    expect(result).toContain("30/30");
  });

  test("should allow updating a previously graded question", async () => {
    // Grade first time
    await executeGradeQuestion(
      { index: 0, score: 20, feedback: "Initial grade", action: "replace" },
      gradingContext,
      homework
    );

    // Re-grade (update)
    await executeGradeQuestion(
      { index: 0, score: 25, feedback: "Updated grade", action: "replace" },
      gradingContext,
      homework
    );

    const grades = await queries.getStudentGrades(db, "student-1", homework.id);
    const q1Grade = grades.find((g) => g.question.index === 0);

    expect(q1Grade?.gradedQuestion.score).toBe(25);
    expect(q1Grade?.gradedQuestion.feedback).toBe("Updated grade");
  });

  // ============================================================================
  // ACTION TESTS: append, replace, deduct
  // ============================================================================

  describe("action: replace", () => {
    test("should replace score with new value", async () => {
      // First grade with replace
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      let grades = await queries.getStudentGrades(db, "student-1", homework.id);
      let q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(10);

      // Replace with new score
      await executeGradeQuestion(
        { index: 0, score: 25, feedback: "Replaced", action: "replace" },
        gradingContext,
        homework
      );

      grades = await queries.getStudentGrades(db, "student-1", homework.id);
      q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(25);
    });

    test("should replace with zero", async () => {
      await executeGradeQuestion(
        { index: 0, score: 20, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 0, feedback: "Reset to zero", action: "replace" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(0);
    });
  });

  describe("action: append", () => {
    test("should add score to current score", async () => {
      // Initial replace to set baseline
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      // Append 5 more points
      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Added 5 points", action: "append" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(15); // 10 + 5
    });

    test("should append multiple times", async () => {
      // Start with 0 (default) and append multiple times
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Part 1", action: "append" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 8, feedback: "Part 2", action: "append" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Part 3", action: "append" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(23); // 10 + 8 + 5
    });

    test("should throw error when append exceeds max points", async () => {
      await executeGradeQuestion(
        { index: 0, score: 25, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      // Try to append 10 more (total would be 35, max is 30)
      await expect(
        executeGradeQuestion(
          { index: 0, score: 10, feedback: "Too much", action: "append" },
          gradingContext,
          homework
        )
      ).rejects.toThrow("Score is greater than the total points available");
    });

    test("should append zero without changing score", async () => {
      await executeGradeQuestion(
        { index: 0, score: 15, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 0, feedback: "No change", action: "append" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(15);
    });
  });

  describe("action: deduct", () => {
    test("should subtract score from current score", async () => {
      // Set initial score
      await executeGradeQuestion(
        { index: 0, score: 25, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      // Deduct 5 points
      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Deducted for error", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(20); // 25 - 5
    });

    test("should allow multiple deductions", async () => {
      await executeGradeQuestion(
        { index: 0, score: 30, feedback: "Full score", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Error 1", action: "deduct" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 3, feedback: "Error 2", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(22); // 30 - 5 - 3
    });

    test("should allow deduction to zero", async () => {
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "All deducted", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(0);
    });

    test("should allow deduction resulting in negative score", async () => {
      // Note: The function doesn't prevent negative scores from deductions
      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Heavy penalty", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(-5); // 5 - 10
    });

    test("should deduct zero without changing score", async () => {
      await executeGradeQuestion(
        { index: 0, score: 20, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      await executeGradeQuestion(
        { index: 0, score: 0, feedback: "No deduction", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(20);
    });
  });

  describe("mixed actions", () => {
    test("should handle replace, append, and deduct in sequence", async () => {
      // Replace with 10
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Initial", action: "replace" },
        gradingContext,
        homework
      );

      // Append 8
      await executeGradeQuestion(
        { index: 0, score: 8, feedback: "Bonus", action: "append" },
        gradingContext,
        homework
      );

      // Deduct 3
      await executeGradeQuestion(
        { index: 0, score: 3, feedback: "Penalty", action: "deduct" },
        gradingContext,
        homework
      );

      // Replace with 20
      await executeGradeQuestion(
        { index: 0, score: 20, feedback: "Regraded", action: "replace" },
        gradingContext,
        homework
      );

      // Append 5
      await executeGradeQuestion(
        { index: 0, score: 5, feedback: "Final bonus", action: "append" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);
      const q1Grade = grades.find((g) => g.question.index === 0);
      expect(q1Grade?.gradedQuestion.score).toBe(25); // 20 + 5
    });

    test("should grade different questions with different actions", async () => {
      // Question 0: append style
      await executeGradeQuestion(
        { index: 0, score: 15, feedback: "Q1 part 1", action: "append" },
        gradingContext,
        homework
      );
      await executeGradeQuestion(
        { index: 0, score: 10, feedback: "Q1 part 2", action: "append" },
        gradingContext,
        homework
      );

      // Question 1: replace style
      await executeGradeQuestion(
        { index: 1, score: 35, feedback: "Q2 full", action: "replace" },
        gradingContext,
        homework
      );

      // Question 2: deduct style
      await executeGradeQuestion(
        { index: 2, score: 30, feedback: "Q3 full", action: "replace" },
        gradingContext,
        homework
      );
      await executeGradeQuestion(
        { index: 2, score: 5, feedback: "Q3 error", action: "deduct" },
        gradingContext,
        homework
      );

      const grades = await queries.getStudentGrades(db, "student-1", homework.id);

      const q1Grade = grades.find((g) => g.question.index === 0);
      const q2Grade = grades.find((g) => g.question.index === 1);
      const q3Grade = grades.find((g) => g.question.index === 2);

      expect(q1Grade?.gradedQuestion.score).toBe(25); // 15 + 10
      expect(q2Grade?.gradedQuestion.score).toBe(35);
      expect(q3Grade?.gradedQuestion.score).toBe(25); // 30 - 5
    });
  });
});

describe("countGradedQuestions", () => {
  let db: DB;
  let homework: Homework;
  let gradingContext: GradingContext;

  beforeEach(async () => {
    db = createInMemoryDb() as any as DB;

    homework = createTestHomework();
    const student = createTestStudent();

    await queries.upsertHomework(db, homework);
    await queries.createQuestionsForStudent(db, homework, student);

    gradingContext = {
      db,
      studentId: student.studentId,
      questionIndex: 0,
      homeworkId: homework.id,
    };
  });

  test("should return 0 when no questions are graded", async () => {
    const count = await queries.countGradedQuestions(db, "student-1", homework.id);
    expect(count).toBe(0);
  });

  test("should count only questions with gradedAt set", async () => {
    // Grade one question
    await executeGradeQuestion(
      { index: 0, score: 25, feedback: "test", action: "replace" },
      gradingContext,
      homework
    );

    const count = await queries.countGradedQuestions(db, "student-1", homework.id);
    expect(count).toBe(1);
  });

  test("should correctly count multiple graded questions", async () => {
    await executeGradeQuestion(
      { index: 0, score: 25, feedback: "test", action: "replace" },
      gradingContext,
      homework
    );
    await executeGradeQuestion(
      { index: 1, score: 35, feedback: "test", action: "replace" },
      gradingContext,
      homework
    );
    await executeGradeQuestion(
      { index: 2, score: 28, feedback: "test", action: "replace" },
      gradingContext,
      homework
    );

    const count = await queries.countGradedQuestions(db, "student-1", homework.id);
    expect(count).toBe(3);
  });
});

// ============================================================================
// listContractFunctions ABI parsing tests
// ============================================================================

describe("listContractFunctions ABI parsing", () => {
  // Helper function that mirrors the parsing logic in executeListContractFunctions
  function parseAbiForFunctionsAndStateVariables(abi: any[]) {
    const allFunctions = abi.filter((item: any) => item.type === "function");

    // State variables are view/pure functions with no inputs (auto-generated getters)
    const stateVariables = allFunctions
      .filter(
        (fn: any) =>
          (fn.stateMutability === "view" || fn.stateMutability === "pure") &&
          (!fn.inputs || fn.inputs.length === 0)
      )
      .map((fn: any) => ({
        name: fn.name,
        type: fn.outputs?.[0]?.type || "unknown",
        outputs:
          fn.outputs?.map((o: any) => ({ type: o.type, name: o.name })) || [],
      }));

    // Regular functions (excluding state variable getters)
    const stateVarNames = new Set(stateVariables.map((v: any) => v.name));
    const functions = allFunctions
      .filter((fn: any) => !stateVarNames.has(fn.name))
      .map((fn: any) => ({
        name: fn.name,
        inputs:
          fn.inputs?.map((i: any) => ({ name: i.name, type: i.type })) || [],
        outputs:
          fn.outputs?.map((o: any) => ({ type: o.type, name: o.name })) || [],
        stateMutability: fn.stateMutability,
        signature: `${fn.name}(${
          fn.inputs?.map((i: any) => i.type).join(",") || ""
        })`,
      }));

    return { functions, stateVariables };
  }

  test("should identify simple state variables", () => {
    const abi = [
      {
        type: "function",
        name: "value",
        inputs: [],
        outputs: [{ name: "", type: "uint256" }],
        stateMutability: "view",
      },
      {
        type: "function",
        name: "owner",
        inputs: [],
        outputs: [{ name: "", type: "address" }],
        stateMutability: "view",
      },
    ];

    const { functions, stateVariables } =
      parseAbiForFunctionsAndStateVariables(abi);

    expect(stateVariables).toHaveLength(2);
    expect(stateVariables[0]!.name).toBe("value");
    expect(stateVariables[0]!.type).toBe("uint256");
    expect(stateVariables[1]!.name).toBe("owner");
    expect(stateVariables[1]!.type).toBe("address");
    expect(functions).toHaveLength(0);
  });

  test("should identify regular functions with inputs", () => {
    const abi = [
      {
        type: "function",
        name: "transfer",
        inputs: [
          { name: "to", type: "address" },
          { name: "amount", type: "uint256" },
        ],
        outputs: [{ name: "", type: "bool" }],
        stateMutability: "nonpayable",
      },
      {
        type: "function",
        name: "balanceOf",
        inputs: [{ name: "account", type: "address" }],
        outputs: [{ name: "", type: "uint256" }],
        stateMutability: "view",
      },
    ];

    const { functions, stateVariables } =
      parseAbiForFunctionsAndStateVariables(abi);

    expect(stateVariables).toHaveLength(0);
    expect(functions).toHaveLength(2);
    expect(functions[0]!.name).toBe("transfer");
    expect(functions[0]!.signature).toBe("transfer(address,uint256)");
    expect(functions[1]!.name).toBe("balanceOf");
    expect(functions[1]!.signature).toBe("balanceOf(address)");
  });

  test("should separate state variables from functions in mixed ABI", () => {
    const abi = [
      // State variable getter (no inputs, view)
      {
        type: "function",
        name: "totalSupply",
        inputs: [],
        outputs: [{ name: "", type: "uint256" }],
        stateMutability: "view",
      },
      // State variable getter (no inputs, view)
      {
        type: "function",
        name: "name",
        inputs: [],
        outputs: [{ name: "", type: "string" }],
        stateMutability: "view",
      },
      // Regular function (has inputs)
      {
        type: "function",
        name: "transfer",
        inputs: [
          { name: "to", type: "address" },
          { name: "amount", type: "uint256" },
        ],
        outputs: [{ name: "", type: "bool" }],
        stateMutability: "nonpayable",
      },
      // Regular view function (has inputs - not a state variable getter)
      {
        type: "function",
        name: "balanceOf",
        inputs: [{ name: "account", type: "address" }],
        outputs: [{ name: "", type: "uint256" }],
        stateMutability: "view",
      },
      // State-changing function
      {
        type: "function",
        name: "mint",
        inputs: [
          { name: "to", type: "address" },
          { name: "amount", type: "uint256" },
        ],
        outputs: [],
        stateMutability: "nonpayable",
      },
      // Event (should be ignored)
      {
        type: "event",
        name: "Transfer",
        inputs: [
          { indexed: true, name: "from", type: "address" },
          { indexed: true, name: "to", type: "address" },
          { indexed: false, name: "value", type: "uint256" },
        ],
      },
    ];

    const { functions, stateVariables } =
      parseAbiForFunctionsAndStateVariables(abi);

    // State variables: totalSupply, name (view with no inputs)
    expect(stateVariables).toHaveLength(2);
    expect(stateVariables.map((v) => v.name).sort()).toEqual([
      "name",
      "totalSupply",
    ]);

    // Functions: transfer, balanceOf, mint (have inputs or are state-changing)
    expect(functions).toHaveLength(3);
    expect(functions.map((f) => f.name).sort()).toEqual([
      "balanceOf",
      "mint",
      "transfer",
    ]);
  });

  test("should handle pure functions with no inputs as state variables", () => {
    const abi = [
      {
        type: "function",
        name: "CONSTANT_VALUE",
        inputs: [],
        outputs: [{ name: "", type: "uint256" }],
        stateMutability: "pure",
      },
    ];

    const { functions, stateVariables } =
      parseAbiForFunctionsAndStateVariables(abi);

    expect(stateVariables).toHaveLength(1);
    expect(stateVariables[0]!.name).toBe("CONSTANT_VALUE");
    expect(functions).toHaveLength(0);
  });

  test("should handle complex output types for state variables", () => {
    const abi = [
      {
        type: "function",
        name: "structValue",
        inputs: [],
        outputs: [
          { name: "a", type: "uint256" },
          { name: "b", type: "string" },
        ],
        stateMutability: "view",
      },
    ];

    const { stateVariables } = parseAbiForFunctionsAndStateVariables(abi);

    expect(stateVariables).toHaveLength(1);
    expect(stateVariables[0]!.name).toBe("structValue");
    expect(stateVariables[0]!.type).toBe("uint256"); // First output type
    expect(stateVariables[0]!.outputs).toHaveLength(2);
  });

  test("should handle empty ABI", () => {
    const abi: any[] = [];

    const { functions, stateVariables } =
      parseAbiForFunctionsAndStateVariables(abi);

    expect(stateVariables).toHaveLength(0);
    expect(functions).toHaveLength(0);
  });

  test("should handle ABI with only events and constructor", () => {
    const abi = [
      {
        type: "constructor",
        inputs: [{ name: "initialOwner", type: "address" }],
      },
      {
        type: "event",
        name: "Transfer",
        inputs: [
          { indexed: true, name: "from", type: "address" },
          { indexed: true, name: "to", type: "address" },
        ],
      },
    ];

    const { functions, stateVariables } =
      parseAbiForFunctionsAndStateVariables(abi);

    expect(stateVariables).toHaveLength(0);
    expect(functions).toHaveLength(0);
  });

  test("should correctly format function signatures", () => {
    const abi = [
      {
        type: "function",
        name: "approve",
        inputs: [
          { name: "spender", type: "address" },
          { name: "amount", type: "uint256" },
        ],
        outputs: [{ name: "", type: "bool" }],
        stateMutability: "nonpayable",
      },
      {
        type: "function",
        name: "transferFrom",
        inputs: [
          { name: "from", type: "address" },
          { name: "to", type: "address" },
          { name: "amount", type: "uint256" },
        ],
        outputs: [{ name: "", type: "bool" }],
        stateMutability: "nonpayable",
      },
    ];

    const { functions } = parseAbiForFunctionsAndStateVariables(abi);

    expect(functions[0]!.signature).toBe("approve(address,uint256)");
    expect(functions[1]!.signature).toBe("transferFrom(address,address,uint256)");
  });

  test("should include stateMutability for functions", () => {
    const abi = [
      {
        type: "function",
        name: "deposit",
        inputs: [],
        outputs: [],
        stateMutability: "payable",
      },
      {
        type: "function",
        name: "withdraw",
        inputs: [{ name: "amount", type: "uint256" }],
        outputs: [],
        stateMutability: "nonpayable",
      },
    ];

    const { functions } = parseAbiForFunctionsAndStateVariables(abi);

    // deposit has no inputs but is payable, so it's a function not a state variable
    expect(functions).toHaveLength(2);
    expect(functions[0]!.name).toBe("deposit");
    expect(functions[0]!.stateMutability).toBe("payable");
    expect(functions[1]!.name).toBe("withdraw");
    expect(functions[1]!.stateMutability).toBe("nonpayable");
  });

  test("should handle mapping getters (view functions with inputs)", () => {
    // When you have `mapping(address => uint256) public balances;`
    // Solidity generates a getter with an input parameter
    const abi = [
      {
        type: "function",
        name: "balances",
        inputs: [{ name: "", type: "address" }],
        outputs: [{ name: "", type: "uint256" }],
        stateMutability: "view",
      },
    ];

    const { functions, stateVariables } =
      parseAbiForFunctionsAndStateVariables(abi);

    // Mapping getters have inputs, so they're treated as regular functions
    expect(stateVariables).toHaveLength(0);
    expect(functions).toHaveLength(1);
    expect(functions[0]!.name).toBe("balances");
    expect(functions[0]!.signature).toBe("balances(address)");
  });

  test("should handle array getters (view functions with uint256 input)", () => {
    // When you have `uint256[] public values;`
    // Solidity generates a getter with an index input
    const abi = [
      {
        type: "function",
        name: "values",
        inputs: [{ name: "", type: "uint256" }],
        outputs: [{ name: "", type: "uint256" }],
        stateMutability: "view",
      },
    ];

    const { functions, stateVariables } =
      parseAbiForFunctionsAndStateVariables(abi);

    // Array getters have inputs, so they're treated as regular functions
    expect(stateVariables).toHaveLength(0);
    expect(functions).toHaveLength(1);
    expect(functions[0]!.name).toBe("values");
  });
});

// ============================================================================
// executeCallContractFunction tests
// ============================================================================

describe("executeCallContractFunction", () => {
  let db: DB;
  let homework: Homework;
  let gradingContext: GradingContext;
  let gradedQuestionId: number;

  const testContractAddress = "0x1234567890123456789012345678901234567890";
  const testAbi = JSON.stringify([
    {
      type: "function",
      name: "getValue",
      inputs: [],
      outputs: [{ name: "", type: "uint256" }],
      stateMutability: "view",
    },
    {
      type: "function",
      name: "setValue",
      inputs: [{ name: "_value", type: "uint256" }],
      outputs: [],
      stateMutability: "nonpayable",
    },
  ]);

  beforeEach(async () => {
    db = createInMemoryDb() as any as DB;

    homework = createTestHomework();
    const student = createTestStudent();

    await queries.upsertHomework(db, homework);
    await queries.createQuestionsForStudent(db, homework, student);

    // Get the graded question ID for creating contracts
    const grades = await queries.getStudentGrades(db, student.studentId, homework.id);
    gradedQuestionId = grades[0]!.gradedQuestion.id;

    gradingContext = {
      db,
      studentId: student.studentId,
      questionIndex: 0,
      homeworkId: homework.id,
    };
  });

  test("should return error when ABI is not found for contract address", async () => {
    const result = await executeCallContractFunction(
      {
        contractAddress: "0x0000000000000000000000000000000000000000",
        functionName: "getValue",
        user: "user1",
      },
      gradingContext
    );

    expect(result.success).toBe(false);
    expect(result.error).toContain("ABI is not available for this contract address");
    expect(result.result).toBeNull();
  });

  test("should lookup ABI by contract address from database", async () => {
    // Create a contract in the database
    await queries.createContract(db, gradedQuestionId, testContractAddress, testAbi);

    // Mock callSolidityFunction to track calls
    const mockResult = { value: 42n };
    const callSolidityFunctionMock = spyOn(solidityModule, "callSolidityFunction").mockResolvedValue(mockResult);

    try {
      const result = await executeCallContractFunction(
        {
          contractAddress: testContractAddress,
          functionName: "getValue",
          user: "user1",
        },
        gradingContext
      );

      expect(result.success).toBe(true);
      expect(result.result).toEqual(mockResult);
      expect(callSolidityFunctionMock).toHaveBeenCalledTimes(1);
      expect(callSolidityFunctionMock).toHaveBeenCalledWith(
        testContractAddress,
        "getValue",
        testAbi,
        "user1",
        [],
        undefined
      );
    } finally {
      callSolidityFunctionMock.mockRestore();
    }
  });

  test("should pass function arguments correctly", async () => {
    await queries.createContract(db, gradedQuestionId, testContractAddress, testAbi);

    const callSolidityFunctionMock = spyOn(solidityModule, "callSolidityFunction").mockResolvedValue({ success: true });

    try {
      await executeCallContractFunction(
        {
          contractAddress: testContractAddress,
          functionName: "setValue",
          user: "user2",
          args: [123],
        },
        gradingContext
      );

      expect(callSolidityFunctionMock).toHaveBeenCalledWith(
        testContractAddress,
        "setValue",
        testAbi,
        "user2",
        [123],
        undefined
      );
    } finally {
      callSolidityFunctionMock.mockRestore();
    }
  });

  test("should pass ETH value correctly", async () => {
    await queries.createContract(db, gradedQuestionId, testContractAddress, testAbi);

    const callSolidityFunctionMock = spyOn(solidityModule, "callSolidityFunction").mockResolvedValue({ success: true });

    try {
      await executeCallContractFunction(
        {
          contractAddress: testContractAddress,
          functionName: "setValue",
          user: "user1",
          args: [],
          value: "1.5",
        },
        gradingContext
      );

      expect(callSolidityFunctionMock).toHaveBeenCalledWith(
        testContractAddress,
        "setValue",
        testAbi,
        "user1",
        [],
        "1.5"
      );
    } finally {
      callSolidityFunctionMock.mockRestore();
    }
  });

  test("should return error when callSolidityFunction throws", async () => {
    await queries.createContract(db, gradedQuestionId, testContractAddress, testAbi);

    const callSolidityFunctionMock = spyOn(solidityModule, "callSolidityFunction").mockRejectedValue(
      new Error("Contract execution reverted")
    );

    try {
      const result = await executeCallContractFunction(
        {
          contractAddress: testContractAddress,
          functionName: "getValue",
          user: "user1",
        },
        gradingContext
      );

      expect(result.success).toBe(false);
      expect(result.error).toBe("Contract execution reverted");
      expect(result.result).toBeNull();
    } finally {
      callSolidityFunctionMock.mockRestore();
    }
  });

  test("should find contract by address regardless of which student deployed it", async () => {
    // Create a different grading context (different student)
    const anotherStudent = { studentId: "student-2", name: "Another Student", gradePerQuestion: [], totalGrade: 0 };
    await queries.createQuestionsForStudent(db, homework, anotherStudent);
    const anotherGrades = await queries.getStudentGrades(db, anotherStudent.studentId, homework.id);
    const anotherGradedQuestionId = anotherGrades[0]!.gradedQuestion.id;

    // Create contract under a different student's graded question
    const differentAddress = "0xabcdef1234567890abcdef1234567890abcdef12";
    await queries.createContract(db, anotherGradedQuestionId, differentAddress, testAbi);

    const callSolidityFunctionMock = spyOn(solidityModule, "callSolidityFunction").mockResolvedValue({ found: true });

    try {
      // Use original student's context but query contract deployed by another student
      const result = await executeCallContractFunction(
        {
          contractAddress: differentAddress,
          functionName: "getValue",
          user: "user1",
        },
        gradingContext // Using original student's context
      );

      // Should successfully find the contract by address
      expect(result.success).toBe(true);
      expect(callSolidityFunctionMock).toHaveBeenCalledTimes(1);
    } finally {
      callSolidityFunctionMock.mockRestore();
    }
  });

  test("should use different user accounts", async () => {
    await queries.createContract(db, gradedQuestionId, testContractAddress, testAbi);

    const callSolidityFunctionMock = spyOn(solidityModule, "callSolidityFunction").mockResolvedValue({ success: true });

    try {
      // Test with different users
      for (const user of ["user1", "user2", "user3", "user4", "user5", "user6"] as const) {
        await executeCallContractFunction(
          {
            contractAddress: testContractAddress,
            functionName: "getValue",
            user,
          },
          gradingContext
        );
      }

      expect(callSolidityFunctionMock).toHaveBeenCalledTimes(6);
    } finally {
      callSolidityFunctionMock.mockRestore();
    }
  });
});
