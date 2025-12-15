import {
  query,
  type SDKResultMessage,
  type SDKSystemMessage,
} from "@anthropic-ai/claude-agent-sdk";
import { encode } from "@toon-format/toon";
import { Sandbox } from "@vercel/sandbox";
import {
  Experimental_Agent as Agent,
  stepCountIs,
  type LanguageModel,
} from "ai";
import z from "zod";
import type { DB } from "../db";
import {
  createHomeworkFeedback,
  createQuestionsForStudent,
  countGradedQuestions,
  getStudentGrades,
  updateGrade,
} from "../db/queries";
import {
  buildSystemPrompt,
  buildUserPrompt,
  type PromptConfig,
} from "../prompts";
import {
  questionSchema,
  type GradingEvent,
  type Homework,
  type Student,
  type Submission,
} from "../schema";
import {
  callContractFunctionTool,
  deploySolidityTool,
  executeCodeTool,
  getContractEventsTool,
  gradeQuestionTool,
  installDependenciesTool,
  type GradingContext,
} from "./tools";
import { tryReturn } from "../utils/try";

const questionJsonSchema = z.toJSONSchema(questionSchema);

// Helper to run grading with sandbox tools (Vercel AI SDK)
async function* runGradingWithSandbox(
  submission: Submission,
  homework: Homework,
  sandbox: Sandbox,
  model: LanguageModel,
  db: DB
): AsyncGenerator<GradingEvent> {
  const encodedHomeworkSpec = encode(homework);

  // Prompt config for direct tool names (non-MCP mode)
  const promptConfig: PromptConfig = { toolNameMode: "direct" };
  const systemPrompt = buildSystemPrompt(questionJsonSchema);
  const userPrompt = buildUserPrompt(encodedHomeworkSpec, promptConfig);

  // Create mutable grading context - questionIndex will be updated during grading
  const gradingContext: GradingContext = {
    db,
    studentId: submission.student.studentId,
    questionIndex: 0,
    homeworkId: homework.id,
  };

  const agent = new Agent({
    model: model,
    tools: {
      gradeQuestion: gradeQuestionTool(gradingContext, homework),
      installDependencies: installDependenciesTool(sandbox),
      executeCode: executeCodeTool(sandbox),
      // Solidity tools (run on host machine, not in sandbox)
      deploySolidity: deploySolidityTool(gradingContext),
      callContractFunction: callContractFunctionTool(gradingContext),
      getContractEvents: getContractEventsTool(gradingContext),
    },
    stopWhen: [
      // Stop when all questions are graded (check DB for gradedAt timestamp)
      () =>
        countGradedQuestions(db, submission.student.studentId, homework.id) >=
        homework.questions.length,
      stepCountIs(20), // Safety fallback to prevent infinite loops
    ],
  });

  const result = agent.stream({
    messages: [
      {
        role: "system",
        content: systemPrompt,
        providerOptions: {
          cacheControl: {
            type: "ephemeral",
          },
        },
      },
      {
        role: "user",
        content: [
          {
            type: "text",
            text: userPrompt,
          },
          {
            type: "file",
            data: await Bun.file(submission.filePath).arrayBuffer(),
            mediaType: "application/pdf",
            providerOptions: {
              cacheControl: {
                type: "ephemeral",
              },
            },
          },
        ],
      },
    ],
  });

  for await (const event of result.fullStream) {
    if (event.type === "text-delta") {
      yield { type: "text_delta", textDelta: event.text };
    }
  }
}

// Helper to run grading with Claude Agent SDK (using stdio MCP server)
async function* runGradingWithClaudeCode(
  submission: Submission,
  homework: Homework,
  _sandbox: Sandbox, // Sandbox is now created in the MCP server subprocess
  _db: DB,
  dbPath: string,
  homeworkSpecPath: string
): AsyncGenerator<GradingEvent> {
  const encodedHomeworkSpec = encode(homework);

  // Prompt config for MCP tool names (Claude Code mode)
  const promptConfig: PromptConfig = {
    toolNameMode: "mcp",
    mcpServerName: "grading-sandbox",
  };
  const systemPrompt = buildSystemPrompt(questionJsonSchema);
  const userPrompt = buildUserPrompt(encodedHomeworkSpec, promptConfig, {
    submissionFilePath: submission.filePath,
  });

  const response = query({
    prompt: userPrompt,
    options: {
      systemPrompt,
      mcpServers: {
        "grading-sandbox": {
          type: "stdio",
          command: "bun",
          args: [
            "src/agent/mcp-server.ts",
            `--student-id=${submission.student.studentId}`,
            `--homework-id=${homework.id}`,
            `--homework-spec=${homeworkSpecPath}`,
            `--db-path=${dbPath}`,
          ],
        },
      },
      allowedTools: [
        "Read",
        "TodoWrite",
        "mcp__grading-sandbox__gradeQuestion",
        "mcp__grading-sandbox__installDependencies",
        "mcp__grading-sandbox__executeCode",
        "mcp__grading-sandbox__deploySolidity",
        "mcp__grading-sandbox__callContractFunction",
        "mcp__grading-sandbox__getContractEvents",
      ],
      includePartialMessages: true,
    },
  });

  // Stream response and yield events
  for await (const message of response) {
    if (message.type === "system") {
      const servers = (message as SDKSystemMessage).mcp_servers;
      if (servers.length !== 1) {
        throw new Error("MCP Server is not running correctly");
      }

      if (servers[0]?.status !== "connected") {
        throw new Error("MCP Server is not connected");
      }
    }

    if (message.type === "user") {
      if (message.tool_use_result) {
        yield {
          type: "tool_use_result",
          toolUseResult: {
            name: message.parent_tool_use_id!,
            result: message.tool_use_result as any,
          },
        };
      }
    }

    if (message.type === "result" && message.subtype === "success") {
      const feedback = message as SDKResultMessage;
      if ("result" in feedback) {
        const [_, error] = tryReturn(() =>
          createHomeworkFeedback(
            _db,
            submission.student.studentId,
            homework.id,
            feedback.result
          )
        );
        if (error) {
          console.error("Error creating homework feedback", error);
        }
      }
      yield { type: "complete", textDelta: message.result };
    }
    // Drain queued events from tool callbacks
    // Handle streaming text from partial messages
    if (message.type === "stream_event") {
      const event = message.event;
      if (event) {
        if (
          event.type === "content_block_delta" &&
          event.delta.type === "text_delta"
        ) {
          yield { type: "text_delta", textDelta: event.delta.text };
        }
        if (event.type === "content_block_start") {
          const contentBlock = event.content_block;
          if (contentBlock.type === "tool_use") {
            yield {
              type: "text_delta",
              textDelta: `\n<calling tool: ${contentBlock.name}>\n`,
            };
          }
        }
      }
    }
  }
}

// Main grading function as async iterator
export async function* gradeSubmission(
  submission: Submission,
  homework: Homework,
  sandbox: Sandbox,
  db: DB,
  dbPath: string,
  homeworkSpecPath: string,
  model?: LanguageModel
): AsyncGenerator<GradingEvent> {
  // Initialize graded questions in DB with score=0
  createQuestionsForStudent(db, homework, submission.student);

  // Emit start event
  yield {
    type: "start",
    student: submission.student,
  };

  try {
    if (!model) {
      yield* runGradingWithClaudeCode(
        submission,
        homework,
        sandbox,
        db,
        dbPath,
        homeworkSpecPath
      );
    } else {
      yield* runGradingWithSandbox(submission, homework, sandbox, model, db);
    }

    // Get grades from DB and calculate total
    const grades = getStudentGrades(
      db,
      submission.student.studentId,
      homework.id
    );
    const totalGrade = grades.reduce(
      (sum, g) => sum + g.gradedQuestion.score,
      0
    );
    const totalPoints = grades.reduce(
      (sum, g) => sum + g.question.possibleScore,
      0
    );
    const homeworkPoints = homework.totalPoints;
    const totalPointsBasedOnHomework =
      totalPoints > 0 ? (totalGrade / totalPoints) * homeworkPoints : 0;

    // Update student with grades from DB
    const gradedStudent: Student = {
      ...submission.student,
      gradePerQuestion: grades.map((g) => ({
        index: g.question.index,
        score: g.gradedQuestion.score,
        feedback: g.gradedQuestion.feedback ?? "",
      })),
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

// Type for grader function (used for dependency injection in tests)
export type GraderFunction = (
  submission: Submission,
  homework: Homework,
  sandbox: Sandbox,
  db: DB,
  dbPath: string,
  homeworkSpecPath: string,
  model?: LanguageModel
) => AsyncGenerator<GradingEvent>;

// Mock grader options
export interface MockGraderOptions {
  /** Scores to assign for each question (defaults to 90% of totalPoints) */
  scores?: number[];
  /** Delay between events in ms (defaults to 10) */
  delay?: number;
}

/**
 * Creates a mock grader for testing purposes.
 * The mock grader saves grades to the DB without calling real AI.
 */
export function createMockGrader(options?: MockGraderOptions): GraderFunction {
  return async function* mockGradeSubmission(
    submission: Submission,
    homework: Homework,
    _sandbox: Sandbox,
    db: DB,
    _dbPath: string,
    _homeworkSpecPath: string,
    _model?: LanguageModel
  ): AsyncGenerator<GradingEvent> {
    const delay = options?.delay ?? 10;

    // Initialize graded questions in DB with score=0
    createQuestionsForStudent(db, homework, submission.student);

    // Emit start event
    yield {
      type: "start",
      student: submission.student,
    };

    // Simulate grading each question
    for (let i = 0; i < homework.questions.length; i++) {
      const question = homework.questions[i]!;
      const score =
        options?.scores?.[i] ?? Math.floor(question.totalPoints * 0.9);

      yield { type: "text_delta", textDelta: `Grading Q${i + 1}... ` };
      await new Promise((resolve) => setTimeout(resolve, delay));

      // Save grade to DB
      updateGrade(
        db,
        submission.student.studentId,
        i,
        homework.id,
        score,
        `Mock feedback for Q${i + 1}`
      );

      yield {
        type: "text_delta",
        textDelta: `Score: ${score}/${question.totalPoints}\n`,
      };
    }

    // Get final grades from DB and calculate total
    const grades = getStudentGrades(
      db,
      submission.student.studentId,
      homework.id
    );
    const totalGrade = grades.reduce(
      (sum, g) => sum + g.gradedQuestion.score,
      0
    );
    const totalPoints = grades.reduce(
      (sum, g) => sum + g.question.possibleScore,
      0
    );
    const homeworkPoints = homework.totalPoints;
    const totalPointsBasedOnHomework =
      totalPoints > 0 ? (totalGrade / totalPoints) * homeworkPoints : 0;

    const gradedStudent: Student = {
      ...submission.student,
      gradePerQuestion: grades.map((g) => ({
        index: g.question.index,
        score: g.gradedQuestion.score,
        feedback: g.gradedQuestion.feedback ?? "",
      })),
      totalGrade: totalPointsBasedOnHomework,
    };

    // Emit complete event
    yield {
      type: "complete",
      student: gradedStudent,
    };
  };
}
