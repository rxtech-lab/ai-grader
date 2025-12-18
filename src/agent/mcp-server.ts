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
  executeListContractFunctions,
  executeGitOperation,
  executeExtractArchive,
  createGradingSandbox,
  cleanupGitRepos,
  installDependenciesSchema,
  executeCodeSchema,
  deploySoliditySchema,
  callContractFunctionSchema,
  getContractEventsSchema,
  listContractFunctionsSchema,
  gitOperationSchema,
  extractArchiveSchema,
  type GradingContext,
  // Enhanced tool descriptions
  GRADE_QUESTION_DESCRIPTION,
  INSTALL_DEPENDENCIES_DESCRIPTION,
  EXECUTE_CODE_DESCRIPTION,
  DEPLOY_SOLIDITY_DESCRIPTION,
  CALL_CONTRACT_FUNCTION_DESCRIPTION,
  GET_CONTRACT_EVENTS_DESCRIPTION,
  LIST_CONTRACT_FUNCTIONS_DESCRIPTION,
  GIT_OPERATION_DESCRIPTION,
  EXTRACT_ARCHIVE_DESCRIPTION,
} from "./tools";
import { getDb } from "../db";
import { gradeQuestionSchema, type Homework } from "../schema";

// Register cleanup handlers for git repos on process exit
process.on("exit", cleanupGitRepos);
process.on("SIGINT", () => {
  cleanupGitRepos();
  process.exit(0);
});
process.on("SIGTERM", () => {
  cleanupGitRepos();
  process.exit(0);
});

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
const db = getDb(dbPath);
const sandbox = await createGradingSandbox();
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
  async (args: { index: number; score: number; feedback: string }) => {
    const result = await executeGradeQuestion(args, gradingContext, homework);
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
  async (args: {
    packages: string[];
    packageManager: "npm" | "pip" | "dnf";
  }) => {
    const result = await executeInstallDependencies(sandbox, args);
    const text = result.success
      ? `Successfully installed packages: ${args.packages.join(", ")}\n${
          result.output
        }`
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
  async (args: {
    code: string;
    language: "javascript" | "typescript" | "python";
    expectedOutput?: string;
    isRetry?: boolean;
  }) => {
    const result = await executeCode(sandbox, args);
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
  async (args: {
    code: string;
    user: "user1" | "user2" | "user3" | "user4" | "user5" | "user6";
    constructorArgs?: unknown[];
  }) => {
    const result = await executeDeploySolidity(args, gradingContext);
    const text = result.success
      ? `Contract deployed successfully!\nAddress: ${result.contractAddress}, Saved contract id: ${result.id}\n${result.message}`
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
  async (args: {
    contractAddress: string;
    functionName: string;
    user: "user1" | "user2" | "user3" | "user4" | "user5" | "user6";
    args?: unknown[];
    value?: string;
  }) => {
    const result = await executeCallContractFunction(args, gradingContext);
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
  async (args: { contractAddress: string; eventName?: string }) => {
    const result = await executeGetContractEvents(args, gradingContext);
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

// Tool 7: gitOperation
server.registerTool(
  "gitOperation",
  {
    description: GIT_OPERATION_DESCRIPTION,
    inputSchema: gitOperationSchema.shape,
  },
  async (args: {
    operation:
      | "clone"
      | "pull"
      | "switch-branch"
      | "checkout"
      | "list-branches"
      | "list-commits";
    repositoryUrl?: string;
    branch?: string;
    commitSha?: string;
    repoPath?: string;
  }) => {
    const result = await executeGitOperation(args);
    let text: string;
    if (result.success) {
      if (result.repoPath) {
        text = `Git operation successful!\nRepository path: ${
          result.repoPath
        }\n${result.output || ""}`;
      } else if (result.branches) {
        text = `Git operation successful!\nBranches:\n${result.branches.join(
          "\n"
        )}`;
      } else if (result.commits) {
        text = `Git operation successful!\nRecent commits:\n${result.commits
          .map(
            (c) =>
              `${c.sha?.slice(0, 7)} - ${c.message} (${c.author}, ${c.date})`
          )
          .join("\n")}`;
      } else {
        text = `Git operation successful!\n${result.output || ""}`;
      }
    } else {
      text = `Git operation failed: ${result.error}`;
    }
    return { content: [{ type: "text", text }] };
  }
);

// Tool 8: listContractFunctions
server.registerTool(
  "listContractFunctions",
  {
    description: LIST_CONTRACT_FUNCTIONS_DESCRIPTION,
    inputSchema: listContractFunctionsSchema.shape,
  },
  async (args: { contractAddress: string }) => {
    const result = await executeListContractFunctions(args, gradingContext);
    const text = result.success
      ? `Found ${result.functionCount} functions and ${
          result.stateVariableCount
        } state variables in contract ${
          result.contractAddress
        }:\n${JSON.stringify(result.functions, null, 2)}`
      : `Failed to list functions: ${result.error}`;
    return { content: [{ type: "text", text }] };
  }
);

// Tool 9: extractArchive
server.registerTool(
  "extractArchive",
  {
    description: EXTRACT_ARCHIVE_DESCRIPTION,
    inputSchema: extractArchiveSchema.shape,
  },
  async (args: { archivePath: string; outputPath?: string }) => {
    const result = await executeExtractArchive(args);
    const text = result.success
      ? `Archive extracted successfully!\nOutput path: ${result.outputPath}\n${
          result.output || ""
        }`
      : `Extraction failed: ${result.error}`;
    return { content: [{ type: "text", text }] };
  }
);

// Connect via stdio transport
const transport = new StdioServerTransport();
await server.connect(transport);
