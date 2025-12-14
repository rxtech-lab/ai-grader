import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import * as yaml from "js-yaml";
import { StdioServerTransport } from "@modelcontextprotocol/sdk/server/stdio.js";
import {
  executeGradeQuestion,
  executeInstallDependencies,
  executeCode,
  executeDeploySolidity,
  executeCallContractFunction,
  executeGetContractEvents,
  createGradingSandbox,
  installDependenciesSchema,
  executeCodeSchema,
  deploySoliditySchema,
  callContractFunctionSchema,
  getContractEventsSchema,
  type GradingContext,
  // Enhanced tool descriptions
  GRADE_QUESTION_DESCRIPTION,
  INSTALL_DEPENDENCIES_DESCRIPTION,
  EXECUTE_CODE_DESCRIPTION,
  DEPLOY_SOLIDITY_DESCRIPTION,
  CALL_CONTRACT_FUNCTION_DESCRIPTION,
  GET_CONTRACT_EVENTS_DESCRIPTION,
} from "./tools";
import { createDb, initializeDb } from "./db";
import {
  gradeQuestionSchema,
  type GradeQuestion,
  type Homework,
} from "./schema";

// Parse CLI arguments
const args = process.argv.slice(2);
const studentId = args
  .find((a) => a.startsWith("--student-id="))
  ?.split("=")[1];
const homeworkId = args
  .find((a) => a.startsWith("--homework-id="))
  ?.split("=")[1];
const homeworkSpecPath = args
  .find((a) => a.startsWith("--homework-spec="))
  ?.split("=")[1];
const dbPath = args.find((a) => a.startsWith("--db-path="))?.split("=")[1];

if (!studentId || !homeworkId || !homeworkSpecPath || !dbPath) {
  console.error(
    "Usage: bun src/mcp-server.ts --student-id=<id> --homework-id=<id> --homework-spec=<path> --db-path=<path>"
  );
  process.exit(1);
}

// Initialize context
const homework: Homework = yaml.load(
  await Bun.file(homeworkSpecPath).text()
) as Homework;
const db = createDb(dbPath);
initializeDb(db);
const sandbox = await createGradingSandbox();
const gradedQuestions: GradeQuestion[] = [];
const gradingContext: GradingContext = {
  db,
  studentId,
  questionIndex: 0,
  homeworkId,
};

// Create MCP server
const server = new McpServer({
  name: "grading-sandbox",
  version: "1.0.0",
});

// Tool 1: gradeQuestion
server.registerTool(
  "gradeQuestion",
  {
    description: GRADE_QUESTION_DESCRIPTION,
    inputSchema: gradeQuestionSchema.shape,
  },
  async (args) => {
    const result = await executeGradeQuestion(
      args as { index: number; score: number; feedback: string },
      gradedQuestions,
      homework
    );
    return { content: [{ type: "text", text: result }] };
  }
);

// Tool 2: installDependencies
server.registerTool(
  "installDependencies",
  {
    description: INSTALL_DEPENDENCIES_DESCRIPTION,
    inputSchema: installDependenciesSchema.shape,
  },
  async (args) => {
    const result = await executeInstallDependencies(
      sandbox,
      args as { packages: string[]; packageManager: "npm" | "pip" | "dnf" }
    );
    const text = result.success
      ? `Successfully installed packages: ${(
          args as { packages: string[] }
        ).packages.join(", ")}\n${result.output}`
      : `Failed to install packages: ${result.error}`;
    return { content: [{ type: "text", text }] };
  }
);

// Tool 3: executeCode
server.registerTool(
  "executeCode",
  {
    description: EXECUTE_CODE_DESCRIPTION,
    inputSchema: executeCodeSchema.shape,
  },
  async (args) => {
    const result = await executeCode(
      sandbox,
      args as {
        code: string;
        language: "javascript" | "typescript" | "python";
        expectedOutput?: string;
        isRetry?: boolean;
      }
    );
    const statusText = result.passed ? "PASSED" : "FAILED";
    let text = `Execution ${statusText}\nOutput: ${result.output}`;
    if (result.error) {
      text += `\nError: ${result.error}`;
    }
    if (result.suggestRetry) {
      text +=
        "\n\nSuggestion: Missing dependencies detected. Install them and retry with isRetry=true.";
    }
    return { content: [{ type: "text", text }] };
  }
);

// Tool 4: deploySolidity
server.registerTool(
  "deploySolidity",
  {
    description: DEPLOY_SOLIDITY_DESCRIPTION,
    inputSchema: deploySoliditySchema.shape,
  },
  async (args) => {
    const result = await executeDeploySolidity(
      args as {
        code: string;
        user: "user1" | "user2" | "user3" | "user4" | "user5" | "user6";
      },
      gradingContext
    );
    const text = result.success
      ? `Contract deployed successfully!\nAddress: ${result.contractAddress}, Saved contract id: ${result.id}`
      : `Deployment failed: ${result.error}`;
    return { content: [{ type: "text", text }] };
  }
);

// Tool 5: callContractFunction
server.registerTool(
  "callContractFunction",
  {
    description: CALL_CONTRACT_FUNCTION_DESCRIPTION,
    inputSchema: callContractFunctionSchema.shape,
  },
  async (args) => {
    const result = await executeCallContractFunction(
      args as {
        contractAddress: string;
        functionName: string;
        user: "user1" | "user2" | "user3" | "user4" | "user5" | "user6";
        args?: unknown[];
      },
      gradingContext
    );
    const text = result.success
      ? `Function call successful!\nResult: ${JSON.stringify(
          result.result,
          null,
          2
        )}`
      : `Function call failed: ${result.error}`;
    return { content: [{ type: "text", text }] };
  }
);

// Tool 6: getContractEvents
server.registerTool(
  "getContractEvents",
  {
    description: GET_CONTRACT_EVENTS_DESCRIPTION,
    inputSchema: getContractEventsSchema.shape,
  },
  async (args) => {
    const result = await executeGetContractEvents(
      args as { contractAddress: string; eventName?: string },
      gradingContext
    );
    const text = result.success
      ? `Found ${result.count} events:\n${JSON.stringify(
          result.events,
          null,
          2
        )}`
      : `Failed to get events: ${result.error}`;
    return { content: [{ type: "text", text }] };
  }
);

// Connect via stdio transport
const transport = new StdioServerTransport();
await server.connect(transport);
