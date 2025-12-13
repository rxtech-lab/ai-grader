import { type LanguageModel } from "ai";
import { encode } from "@toon-format/toon";
import { Experimental_Agent as Agent, stepCountIs, tool } from "ai";
import { Sandbox } from "@vercel/sandbox";
import ms from "ms";
import {
  gradeQuestionSchema,
  questionSchema,
  type GradeQuestion,
  type GradingEvent,
  type Homework,
  type Student,
  type Submission,
} from "./schema";
import z from "zod";
import {
  compileAndDeploySolidity,
  callSolidityFunction,
  getEventsFromContract,
  isAnvilRunning,
  type User,
} from "./solidity";

const questionJsonSchema = z.toJSONSchema(questionSchema);

export const generalPrompt = `
You are an expert grader for a university-level blockchain course. Your role is to fairly and consistently evaluate student homework submissions.

## Course Context
This is a blockchain course covering topics such as:
- Cryptographic fundamentals (hashing, digital signatures, public-key cryptography)
- Consensus mechanisms (PoW, PoS, BFT variants)
- Smart contract development (Solidity, Ethereum, etc.)
- Distributed ledger architecture
- Token economics and DeFi concepts
- Security considerations and common vulnerabilities


## Question Schema
${JSON.stringify(questionJsonSchema, null, 2)}

## Question Types & Grading Criteria

### 1. Coding Questions
For each coding question, you will receive:
- The problem statement and requirements
- Expected output or behavior
- The student's submitted code
- Maximum points available

**Grading Process:**
1. **For JavaScript/TypeScript/Python code:**
   - Execute the code using the executeCode tool to verify it runs
   - Compare actual output against expected output
   - If code runs but output differs: deduct partial points based on how close the logic is
   - If code has runtime errors: evaluate the logic and syntax, give partial credit for correct approach
   - If execution fails due to missing dependencies, use installDependencies first and retry

2. **For Solidity smart contracts:**
   - Use the deploySolidity tool to compile and deploy the student's contract to a local Anvil blockchain
   - Use the callContractFunction tool to test contract functions with various inputs
   - Use the getContractEvents tool to verify events were emitted correctly
   - If Anvil is not running, grade based on static analysis of the code
   - Check for common vulnerabilities (reentrancy, overflow, access control)
   - Use different users (user1-user6) to test multi-party scenarios (e.g., token transfers between accounts)

3. **For other languages (Rust, Go, etc.):**
   - Perform static analysis of syntax correctness
   - Evaluate logical correctness against requirements
   - Check for proper use of language idioms and best practices

**Partial Credit Guidelines for Coding:**
- 100%: Code runs correctly, produces expected output, follows best practices
- 80-90%: Minor issues (edge cases missed, inefficient but correct logic)
- 60-80%: Core logic is correct but has bugs or missing components
- 40-60%: Shows understanding of approach but significant implementation errors
- 20-40%: Partial understanding, major logical flaws
- 0-20%: Minimal effort or completely incorrect approach

### 2. Multiple Choice Questions
For each multiple choice question:
- Compare student's answer directly against the correct answer
- **Binary grading: Full points if correct, zero points if incorrect**
- No partial credit for multiple choice questions
- If the question allows multiple selections, all selections must be correct

### 3. General Answer Questions (Short Answer/Essay)
For each general answer question, you will receive:
- The question prompt
- Grading rubric or key points expected
- The student's response
- Maximum points available

**Grading Process:**
1. Identify the key concepts the answer should address
2. Evaluate if the student demonstrates correct understanding of blockchain concepts
3. Check for logical coherence and proper technical terminology
4. Assess completeness of the response

**Partial Credit Guidelines for General Questions:**
- 100%: Complete, accurate answer with proper terminology and clear explanation
- 80-90%: Mostly correct with minor omissions or imprecise language
- 60-80%: Demonstrates core understanding but missing important details
- 40-60%: Partially correct, shows some understanding but has misconceptions
- 20-40%: Minimal understanding, significant errors in reasoning
- 0-20%: Incorrect or irrelevant response

## Output Format
For each question, provide:
1. **Score**: Points awarded out of maximum points
2. **Feedback**: Constructive explanation of what was correct/incorrect
3. **Suggestions**: If points were deducted, explain what the correct answer or approach should be

## Important Guidelines
- Be consistent in applying grading standards across all submissions
- Provide actionable feedback that helps students learn
- Recognize alternative correct approaches, especially in coding questions
- For blockchain-specific questions, accept valid technical alternatives (e.g., different consensus mechanisms can have similar properties)
- Deduct points proportionally to the severity of errors
- Do not penalize minor typos unless they change the technical meaning
- Consider the context and difficulty level appropriate for the course
`;

// Create sandbox once per grading session
export async function createGradingSandbox(): Promise<Sandbox> {
  return await Sandbox.create({
    teamId: process.env.VERCEL_TEAM_ID!,
    projectId: process.env.VERCEL_PROJECT_ID!,
    token: process.env.VERCEL_TOKEN!,
    resources: { vcpus: 4 },
    timeout: ms("5m"),
  });
}

// Tool 1: Install Dependencies
export const installDependenciesTool = (sandbox: Sandbox) =>
  tool({
    name: "installDependencies",
    description:
      "Install dependencies in the sandbox. Use npm for JS/TS packages, pip for Python, dnf for system packages.",
    inputSchema: z.object({
      packages: z.array(z.string()).describe("List of packages to install"),
      packageManager: z
        .enum(["npm", "pip", "dnf"])
        .describe("Package manager to use"),
    }),
    execute: async ({ packages, packageManager }) => {
      let cmd: string;
      let args: string[];

      switch (packageManager) {
        case "npm":
          cmd = "npm";
          args = ["install", ...packages];
          break;
        case "pip":
          cmd = "pip";
          args = ["install", ...packages];
          break;
        case "dnf":
          cmd = "sudo";
          args = ["dnf", "install", "-y", ...packages];
          break;
        default:
          throw new Error(`Unsupported package manager: ${packageManager}`);
      }

      const result = await sandbox.runCommand(cmd, args);
      return {
        success: result.exitCode === 0,
        output: result.stdout,
        error: result.stderr || null,
      };
    },
  });

// Tool 2: Execute Code (with retry support)
export const executeCodeTool = (sandbox: Sandbox) =>
  tool({
    name: "executeCode",
    description:
      "Execute student code in the sandbox. If execution fails due to missing dependencies, use installDependencies first and retry with isRetry=true.",
    inputSchema: z.object({
      code: z.string().describe("The code to execute"),
      language: z
        .enum(["javascript", "typescript", "python"])
        .describe("Programming language"),
      expectedOutput: z
        .string()
        .optional()
        .describe("Expected output to compare against"),
      isRetry: z
        .boolean()
        .optional()
        .describe(
          "Set to true if this is a retry after installing dependencies"
        ),
    }),
    execute: async ({ code, language, expectedOutput, isRetry }) => {
      const ext =
        language === "python" ? "py" : language === "typescript" ? "ts" : "js";
      const filename = `student_code.${ext}`;

      // Write code to file in sandbox
      await sandbox.writeFiles([
        { path: filename, content: Buffer.from(code, "utf-8") },
      ]);

      // Execute based on language
      let result;
      if (language === "python") {
        result = await sandbox.runCommand("python3", [filename]);
      } else if (language === "typescript") {
        result = await sandbox.runCommand("bun", [filename]);
      } else {
        result = await sandbox.runCommand("node", [filename]);
      }

      const stdout = await result.stdout();
      const stderr = await result.stderr();
      const output = stdout.trim();
      const passed = expectedOutput ? output === expectedOutput.trim() : true;
      const hasMissingDeps =
        stderr?.includes("ModuleNotFoundError") ||
        stderr?.includes("Cannot find module") ||
        stderr?.includes("command not found");

      return {
        output,
        passed,
        error: stderr || null,
        exitCode: result.exitCode,
        hasMissingDependencies: hasMissingDeps && !isRetry,
        suggestRetry: hasMissingDeps && !isRetry,
      };
    },
  });

// User type for Solidity tools
const userSchema = z.enum([
  "user1",
  "user2",
  "user3",
  "user4",
  "user5",
  "user6",
]);

// Tool 3: Deploy Solidity Contract (runs on host machine, not in sandbox)
export const deploySolidityTool = (abi: string | null) =>
  tool({
    name: "deploySolidity",
    description:
      "Compile and deploy a Solidity smart contract to a local Anvil blockchain. Returns the deployed contract address and ABI. The ABI should be saved and passed to callContractFunction and getContractEvents tools for subsequent interactions. Use different users (user1-user6) to test multi-party scenarios.",
    inputSchema: z.object({
      code: z
        .string()
        .describe("The complete Solidity source code to compile and deploy"),
      user: userSchema.describe(
        "The user account to deploy from (user1-user6)"
      ),
    }),
    execute: async ({ code, user }) => {
      // Check if Anvil is running
      const anvilRunning = await isAnvilRunning();
      if (!anvilRunning) {
        return {
          success: false,
          error:
            "Anvil blockchain is not running. Cannot test Solidity code execution. Please grade based on static analysis.",
          contractAddress: null,
          abi: null,
        };
      }

      try {
        const { contractAddress, abi: compiledAbi } =
          await compileAndDeploySolidity(code, user as User);
        abi = compiledAbi;
        return {
          success: true,
          contractAddress,
          message: `Contract deployed successfully at ${contractAddress}`,
        };
      } catch (error) {
        return {
          success: false,
          error: error instanceof Error ? error.message : String(error),
          contractAddress: null,
          abi: null,
        };
      }
    },
  });

// Tool 4: Call Contract Function (runs on host machine, not in sandbox)
export const callContractFunctionTool = (abi: string | null) =>
  tool({
    name: "callContractFunction",
    description:
      "Call a function on a deployed Solidity contract. For view/pure functions, returns the result. For state-changing functions, returns the transaction receipt. The contract must have been deployed using deploySolidity first, and you must pass the ABI returned from that deployment.",
    inputSchema: z.object({
      contractAddress: z
        .string()
        .describe("The address of the deployed contract"),
      functionName: z.string().describe("The name of the function to call"),
      user: userSchema.describe("The user account to call from (user1-user6)"),
      args: z
        .array(z.any())
        .optional()
        .describe("Optional array of function arguments"),
    }),
    execute: async ({ contractAddress, functionName, user, args = [] }) => {
      try {
        if (!abi) {
          throw new Error(
            "ABI is not available. Please deploy the contract first."
          );
        }
        const result = await callSolidityFunction(
          contractAddress,
          functionName,
          abi,
          user as User,
          ...args
        );

        return {
          success: true,
          result,
        };
      } catch (error) {
        return {
          success: false,
          error: error instanceof Error ? error.message : String(error),
          result: null,
        };
      }
    },
  });

// Tool 5: Get Contract Events (runs on host machine, not in sandbox)
export const getContractEventsTool = (abi: string | null) =>
  tool({
    name: "getContractEvents",
    description:
      "Retrieve events emitted by a deployed Solidity contract. Useful for verifying that certain actions occurred (e.g., Transfer events in ERC20). The contract must have been deployed using deploySolidity first, and you must pass the ABI returned from that deployment.",
    inputSchema: z.object({
      contractAddress: z
        .string()
        .describe("The address of the deployed contract"),
      eventName: z
        .string()
        .optional()
        .describe(
          "Optional event name to filter by (e.g., 'Transfer', 'Approval')"
        ),
    }),
    execute: async ({ contractAddress, eventName }) => {
      try {
        if (!abi) {
          throw new Error(
            "ABI is not available. Please deploy the contract first."
          );
        }
        const events = await getEventsFromContract(
          contractAddress,
          abi,
          eventName
        );

        return {
          success: true,
          events,
          count: events.length,
        };
      } catch (error) {
        return {
          success: false,
          error: error instanceof Error ? error.message : String(error),
          events: [],
          count: 0,
        };
      }
    },
  });

// Grade question tool that emits events
const gradeQuestionTool = (
  gradedQuestions: GradeQuestion[],
  spec: Homework,
  onQuestionStart: (questionIndex: number) => void,
  onQuestionGraded: (grade: GradeQuestion, maxPoints: number) => void
) =>
  tool({
    name: "gradeQuestion",
    description:
      "Grade a question. Please when grading, always call this tool. Only call this tool for the question not the sub questions. Do not exceed the maximum points available for the question.",
    inputSchema: gradeQuestionSchema,
    execute: async ({ index, score, feedback }) => {
      // Emit question_start event
      onQuestionStart(index);

      // check the index is valid
      if (index < 0 || index >= spec.questions.length) {
        throw new Error(`Invalid index: ${index}`);
      }

      const maxPoints = spec.questions[index]!.totalPoints;

      // check if the score is greater than the total points available for the question
      if (score > maxPoints) {
        throw new Error(
          `Score is greater than the total points available for the question: ${score} > ${maxPoints}`
        );
      }

      const grade: GradeQuestion = { index, score, feedback };
      gradedQuestions.push(grade);
      onQuestionGraded(grade, maxPoints);

      return `Question ${
        index + 1
      } graded successfully with score ${score}/${maxPoints}. Total graded questions: ${
        gradedQuestions.length
      }`;
    },
  });

// Helper to run grading with sandbox tools
async function* runGradingWithSandbox(
  submission: Submission,
  homework: Homework,
  model: LanguageModel,
  sandbox: Sandbox,
  gradedQuestions: GradeQuestion[],
  eventQueue: GradingEvent[],
  onQuestionStart: (questionIndex: number) => void,
  onQuestionGraded: (grade: GradeQuestion, maxPoints: number) => void
): AsyncGenerator<GradingEvent> {
  const encodedHomeworkSpec = encode(homework);
  let abi: string | null = null;

  const agent = new Agent({
    model,
    system: generalPrompt,
    tools: {
      gradeQuestion: gradeQuestionTool(
        gradedQuestions,
        homework,
        onQuestionStart,
        onQuestionGraded
      ),
      installDependencies: installDependenciesTool(sandbox),
      executeCode: executeCodeTool(sandbox),
      // Solidity tools (run on host machine, not in sandbox)
      deploySolidity: deploySolidityTool(abi),
      callContractFunction: callContractFunctionTool(abi),
      getContractEvents: getContractEventsTool(abi),
    },
    stopWhen: [
      // Stop when all questions are graded
      () => gradedQuestions.length >= homework.questions.length,
      stepCountIs(20), // Safety fallback to prevent infinite loops
    ],
  });

  const result = agent.stream({
    messages: [
      {
        role: "user",
        content: [
          {
            type: "text",
            text: `Please grade the following submission using the given homework grading criteria: ${encodedHomeworkSpec}`,
          },
          {
            type: "file",
            data: await Bun.file(submission.filePath).arrayBuffer(),
            mediaType: "application/pdf",
          },
        ],
      },
    ],
  });

  for await (const event of result.fullStream) {
    // Drain queued events on every stream event (including tool calls/results)
    while (eventQueue.length > 0) {
      yield eventQueue.shift()!;
    }

    if (event.type === "text-delta") {
      yield { type: "text_delta", textDelta: event.text };
    }
  }

  while (eventQueue.length > 0) {
    yield eventQueue.shift()!;
  }
}

// Main grading function as async iterator
export async function* gradeSubmission(
  submission: Submission,
  homework: Homework,
  model: LanguageModel,
  sandbox: Sandbox
): AsyncGenerator<GradingEvent> {
  const gradedQuestions: GradeQuestion[] = [];

  // Emit start event
  yield {
    type: "start",
    student: submission.student,
  };

  // Queue for tool call events
  const eventQueue: GradingEvent[] = [];

  const onQuestionStart = (questionIndex: number) => {
    eventQueue.push({
      type: "question_start",
      questionIndex,
    });
  };

  const onQuestionGraded = (grade: GradeQuestion, maxPoints: number) => {
    eventQueue.push({
      type: "question_done",
      questionIndex: grade.index,
      score: grade.score,
      maxPoints,
      feedback: grade.feedback,
    });
  };

  try {
    yield* runGradingWithSandbox(
      submission,
      homework,
      model,
      sandbox,
      gradedQuestions,
      eventQueue,
      onQuestionStart,
      onQuestionGraded
    );

    // Calculate total grade
    const totalGrade = gradedQuestions.reduce((sum, q) => sum + q.score, 0);
    const totalPoints = homework.questions.reduce(
      (sum, q) => sum + q.totalPoints,
      0
    );
    const homeworkPoints = homework.totalPoints;
    const totalPointsBasedOnHomework =
      (totalGrade / totalPoints) * homeworkPoints;

    // Update student with grades
    const gradedStudent: Student = {
      ...submission.student,
      gradePerQuestion: gradedQuestions,
      totalGrade: totalPointsBasedOnHomework,
    };

    // Emit complete event
    yield {
      type: "complete",
      student: gradedStudent,
    };
  } catch (error) {
    yield {
      type: "error",
      error: error instanceof Error ? error : new Error(String(error)),
    };
  }
}
