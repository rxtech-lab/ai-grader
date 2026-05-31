import { Sandbox } from "@vercel/sandbox";
import { tool } from "ai";
import ms from "ms";
import z from "zod";
import { tmpdir } from "node:os";
import { join, dirname } from "node:path";
import { rmSync } from "node:fs";
import { type Homework, gradeQuestionSchema } from "../schema";
import {
  isAnvilRunning,
  compileAndDeploySolidity,
  type User,
  callSolidityFunction,
  getEventsFromContract,
} from "./solidity";

import type { DB } from "../db";
import {
  saveContractByStudent,
  getAbiByContractAddress,
  updateGrade,
  countGradedQuestions,
  getStudentQuestionByIndex,
} from "../db/queries";

// Grading context for Solidity tools
export interface GradingContext {
  db: DB;
  studentId: string;
  questionIndex: number;
  homeworkId: string;
}

// ============================================================================
// ENHANCED TOOL DESCRIPTIONS
// These emphasize mandatory usage and proper workflow
// ============================================================================

export const GRADE_QUESTION_DESCRIPTION = `MANDATORY: Grade a question and record the score in the system.
YOU MUST call this tool for EVERY question - scores are NOT saved to the system otherwise.
Only call this tool for top-level questions, not sub-questions.
Do not exceed the maximum points available for the question.
DO NOT skip this tool. DO NOT just mention scores in text - the system cannot capture it.`;

export const INSTALL_DEPENDENCIES_DESCRIPTION = `Install dependencies in the sandbox before retrying code execution.
Use npm for JavaScript/TypeScript packages, pip for Python packages, dnf for system packages.
Call this when executeCode fails due to missing modules, then retry with isRetry=true.`;

export const EXECUTE_CODE_DESCRIPTION = `Execute student code in the sandbox to verify it runs correctly.
REQUIRED for grading JavaScript/TypeScript/Python coding questions.
Compare actual output against expected output before determining the score.
If execution fails due to missing dependencies, use installDependencies first and retry with isRetry=true.
DO NOT grade coding questions based on code review alone - execute the code first.`;

export const DEPLOY_SOLIDITY_DESCRIPTION = `REQUIRED FIRST STEP for Solidity grading: Compile and deploy a smart contract to Anvil.
You MUST call this before callContractFunction or getContractEvents.
This validates that the code compiles correctly and is syntactically valid.
Returns the contract address needed for subsequent function calls.
Use different users (user1-user6) to test deployment from different accounts.`;

export const CALL_CONTRACT_FUNCTION_DESCRIPTION = `REQUIRED SECOND STEP for Solidity grading: Test contract functions after deployment.
You MUST test the functions mentioned in requirements before grading - do not grade based on code review alone.
For view/pure functions, returns the result. For state-changing functions, returns the transaction receipt.
Use different users (user1-user6) to test multi-party scenarios (e.g., sender vs receiver in transfers).
If requirements say "implement function X", you MUST call that function to verify it works.
For payable functions, use the 'value' parameter to send ETH (in ether, e.g., "1.5" for 1.5 ETH).`;

export const GET_CONTRACT_EVENTS_DESCRIPTION = `VERIFICATION STEP for Solidity grading: Check events emitted by the contract.
Call this after executing state-changing functions to verify events were emitted correctly.
Required when the homework specifies event requirements (e.g., Transfer events in ERC20).
Optional event name filter to check specific events.`;

export const LIST_CONTRACT_FUNCTIONS_DESCRIPTION = `List all available functions and state variables in a deployed smart contract.
Call this tool after deploying a contract to see what functions are available and their signatures.
Returns function names, parameters (with types), return types, and state mutability.
Also returns public state variables (view functions with no inputs).
Use this to understand the contract interface before calling specific functions.`;

export const GIT_OPERATION_DESCRIPTION = `Git operations for cloning and managing student repositories.
Use this tool when a student provides a GitHub URL instead of inline code.
WORKFLOW:
1. Clone the repository using 'clone' operation - this returns the local path
2. Use Grep tool to explore the folder structure
3. Use Read tool to examine specific files
4. Continue with normal grading using the cloned code

Operations:
- clone: Clone a GitHub repository to a temporary folder (returns repoPath)
- pull: Pull latest changes in a cloned repository
- switch-branch: Switch to a different branch
- checkout: Checkout a specific commit or branch
- list-branches: List all branches in the repository
- list-commits: List recent commits in the repository`;

export const EXTRACT_ARCHIVE_DESCRIPTION = `Extract compressed archive files (zip, tar, tar.gz, tar.bz2, tgz).
Automatically detects the archive type and uses the appropriate extraction method.
Use this when a student submits code as a compressed archive file.
Returns the path to the extracted folder for subsequent file operations.`;

// ============================================================================
// GIT OPERATION TOOL
// ============================================================================

const GIT_TEMP_DIR = "grader-git";
// Cleanup function - uses synchronous rmSync which works in 'exit' handler
export function cleanupGitRepos() {
  const graderGitPath = join(tmpdir(), GIT_TEMP_DIR);
  try {
    rmSync(graderGitPath, { recursive: true, force: true });
  } catch (err) {
    console.error(`Failed to cleanup git repos: ${graderGitPath}`);
    console.error(err);
  }
}

// Schema for gitOperation tool
export const gitOperationSchema = z.object({
  operation: z
    .enum([
      "clone",
      "pull",
      "switch-branch",
      "checkout",
      "list-branches",
      "list-commits",
    ])
    .describe("The git operation to perform"),
  repositoryUrl: z
    .string()
    .optional()
    .describe(
      "The GitHub repository URL to clone (required for 'clone' operation)"
    ),
  branch: z
    .string()
    .optional()
    .describe(
      "The branch name (required for 'switch-branch', optional for 'checkout')"
    ),
  commitSha: z
    .string()
    .optional()
    .describe("The commit SHA to checkout (optional for 'checkout' operation)"),
  repoPath: z
    .string()
    .optional()
    .describe(
      "The local path to the cloned repository (required for all operations except 'clone')"
    ),
});

// Execute function for gitOperation tool
export async function executeGitOperation(
  params: z.infer<typeof gitOperationSchema>
) {
  const { operation, repositoryUrl, branch, commitSha, repoPath } = params;

  try {
    switch (operation) {
      case "clone": {
        if (!repositoryUrl) {
          return {
            success: false,
            error: "repositoryUrl is required for clone operation",
          };
        }

        // Create temp folder with random suffix
        const tempPath = join(
          tmpdir(),
          GIT_TEMP_DIR,
          `${crypto.randomUUID().slice(0, 8)}`
        );

        // Clone the repository
        const result =
          await Bun.$`git clone --depth 1 ${repositoryUrl} ${tempPath}`.quiet();

        if (result.exitCode !== 0) {
          return {
            success: false,
            error: `Failed to clone repository: ${result.stderr.toString()}`,
          };
        }

        return {
          success: true,
          repoPath: tempPath,
          output: `Repository cloned successfully to ${tempPath}`,
        };
      }

      case "pull": {
        if (!repoPath) {
          return {
            success: false,
            error: "repoPath is required for pull operation",
          };
        }

        const result = await Bun.$`git -C ${repoPath} pull`.quiet();

        return {
          success: result.exitCode === 0,
          output: result.stdout.toString(),
          error: result.exitCode !== 0 ? result.stderr.toString() : undefined,
        };
      }

      case "switch-branch": {
        if (!repoPath) {
          return {
            success: false,
            error: "repoPath is required for switch-branch operation",
          };
        }
        if (!branch) {
          return {
            success: false,
            error: "branch is required for switch-branch operation",
          };
        }

        const result = await Bun.$`git -C ${repoPath} switch ${branch}`.quiet();

        return {
          success: result.exitCode === 0,
          output: result.stdout.toString(),
          error: result.exitCode !== 0 ? result.stderr.toString() : undefined,
        };
      }

      case "checkout": {
        if (!repoPath) {
          return {
            success: false,
            error: "repoPath is required for checkout operation",
          };
        }
        const target = commitSha || branch;
        if (!target) {
          return {
            success: false,
            error:
              "either commitSha or branch is required for checkout operation",
          };
        }

        const result =
          await Bun.$`git -C ${repoPath} checkout ${target}`.quiet();

        return {
          success: result.exitCode === 0,
          output: result.stdout.toString(),
          error: result.exitCode !== 0 ? result.stderr.toString() : undefined,
        };
      }

      case "list-branches": {
        if (!repoPath) {
          return {
            success: false,
            error: "repoPath is required for list-branches operation",
          };
        }

        const result = await Bun.$`git -C ${repoPath} branch -a`.quiet();

        if (result.exitCode !== 0) {
          return {
            success: false,
            error: result.stderr.toString(),
          };
        }

        const branches = result.stdout
          .toString()
          .split("\n")
          .map((b) => b.trim().replace(/^\* /, ""))
          .filter(Boolean);

        return {
          success: true,
          branches,
          output: `Found ${branches.length} branches`,
        };
      }

      case "list-commits": {
        if (!repoPath) {
          return {
            success: false,
            error: "repoPath is required for list-commits operation",
          };
        }

        const result =
          await Bun.$`git -C ${repoPath} log --oneline -20 --format=%H|%s|%an|%ad --date=short`.quiet();

        if (result.exitCode !== 0) {
          return {
            success: false,
            error: result.stderr.toString(),
          };
        }

        const commits = result.stdout
          .toString()
          .split("\n")
          .filter(Boolean)
          .map((line) => {
            const [sha, message, author, date] = line.split("|");
            return { sha, message, author, date };
          });

        return {
          success: true,
          commits,
          output: `Found ${commits.length} recent commits`,
        };
      }

      default:
        return {
          success: false,
          error: `Unknown operation: ${operation}`,
        };
    }
  } catch (error) {
    return {
      success: false,
      error: error instanceof Error ? error.message : String(error),
    };
  }
}

// Git Operation Tool (Vercel AI SDK)
export const gitOperationTool = () =>
  tool({
    name: "gitOperation",
    description: GIT_OPERATION_DESCRIPTION,
    inputSchema: gitOperationSchema,
    execute: (params) => executeGitOperation(params),
  });

// ============================================================================
// EXTRACT ARCHIVE TOOL
// ============================================================================

// Schema for extractArchive tool
export const extractArchiveSchema = z.object({
  archivePath: z
    .string()
    .describe("The absolute path to the archive file to extract"),
  outputPath: z
    .string()
    .optional()
    .describe(
      "Optional output directory. If not specified, extracts to same directory as archive"
    ),
});

// Execute function for extractArchive tool
export async function executeExtractArchive(
  params: z.infer<typeof extractArchiveSchema>
) {
  const { archivePath, outputPath } = params;

  const ext = archivePath.toLowerCase();
  const outputDir = outputPath || dirname(archivePath);

  try {
    let result;
    if (ext.endsWith(".zip")) {
      result = await Bun.$`unzip -o ${archivePath} -d ${outputDir}`.quiet();
    } else if (ext.endsWith(".tar.gz") || ext.endsWith(".tgz")) {
      result = await Bun.$`tar -xzf ${archivePath} -C ${outputDir}`.quiet();
    } else if (ext.endsWith(".tar.bz2") || ext.endsWith(".tbz2")) {
      result = await Bun.$`tar -xjf ${archivePath} -C ${outputDir}`.quiet();
    } else if (ext.endsWith(".tar")) {
      result = await Bun.$`tar -xf ${archivePath} -C ${outputDir}`.quiet();
    } else {
      return {
        success: false,
        error: `Unsupported archive format: ${archivePath}. Supported: .zip, .tar, .tar.gz, .tgz, .tar.bz2, .tbz2`,
      };
    }

    return {
      success: result.exitCode === 0,
      outputPath: outputDir,
      output: result.stdout.toString(),
      error: result.exitCode !== 0 ? result.stderr.toString() : undefined,
    };
  } catch (error) {
    return {
      success: false,
      error: error instanceof Error ? error.message : String(error),
    };
  }
}

// Extract Archive Tool (Vercel AI SDK)
export const extractArchiveTool = () =>
  tool({
    name: "extractArchive",
    description: EXTRACT_ARCHIVE_DESCRIPTION,
    inputSchema: extractArchiveSchema,
    execute: (params) => executeExtractArchive(params),
  });

// Create sandbox once per grading session
export async function createGradingSandbox(): Promise<Sandbox> {
  return await Sandbox.create({
    teamId: process.env.VERCEL_TEAM_ID!,
    projectId: process.env.VERCEL_PROJECT_ID!,
    token: process.env.VERCEL_TOKEN!,
    resources: { vcpus: 2 },
    timeout: ms("5m"),
  });
}

// Schema for installDependencies tool
export const installDependenciesSchema = z.object({
  packages: z.array(z.string()).describe("List of packages to install"),
  packageManager: z
    .enum(["npm", "pip", "dnf"])
    .describe("Package manager to use"),
});

// Execute function for installDependencies tool
export async function executeInstallDependencies(
  sandbox: Sandbox,
  params: z.infer<typeof installDependenciesSchema>
) {
  const { packages, packageManager } = params;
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
}

// Tool 1: Install Dependencies (Vercel AI SDK)
export const installDependenciesTool = (sandbox: Sandbox) =>
  tool({
    name: "installDependencies",
    description: INSTALL_DEPENDENCIES_DESCRIPTION,
    inputSchema: installDependenciesSchema,
    execute: (params) => executeInstallDependencies(sandbox, params),
  });

// Schema for executeCode tool
export const executeCodeSchema = z.object({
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
    .describe("Set to true if this is a retry after installing dependencies"),
});

// Execute function for executeCode tool
export async function executeCode(
  sandbox: Sandbox,
  params: z.infer<typeof executeCodeSchema>
) {
  const { code, language, expectedOutput, isRetry } = params;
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
}

// Tool 2: Execute Code (Vercel AI SDK)
export const executeCodeTool = (sandbox: Sandbox) =>
  tool({
    name: "executeCode",
    description: EXECUTE_CODE_DESCRIPTION,
    inputSchema: executeCodeSchema,
    execute: (params) => executeCode(sandbox, params),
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

// Schema for deploySolidity tool
export const deploySoliditySchema = z.object({
  code: z
    .string()
    .describe("The complete Solidity source code to compile and deploy"),
  user: userSchema.describe("The user account to deploy from (user1-user6)"),
  contractName: z
    .string()
    .optional()
    .describe(
      "The name of the contract to deploy. Sometimes we have multiple contracts in the same file, so we need to specify the name of the contract to deploy."
    ),
  constructorArgs: z
    .array(z.any())
    .optional()
    .describe(
      "Optional array of constructor arguments to pass to the contract"
    ),
  viaIR: z
    .boolean()
    .optional()
    .describe(
      "Enable IR-based code generator. Helps with 'Stack too deep' errors and can produce more optimized bytecode."
    ),
});

// Execute function for deploySolidity tool
export async function executeDeploySolidity(
  params: z.infer<typeof deploySoliditySchema>,
  ctx: GradingContext
) {
  const { code, user, constructorArgs, contractName, viaIR } = params;
  const { db, studentId, questionIndex, homeworkId } = ctx;

  // Check if Anvil is running
  const anvilRunning = await isAnvilRunning();
  if (!anvilRunning) {
    return {
      success: false,
      error:
        "Anvil blockchain is not running. Cannot test Solidity code execution. Please grade based on static analysis.",
      contractAddress: null,
    };
  }

  try {
    const { contractAddress, abi: compiledAbi } =
      await compileAndDeploySolidity(
        contractName,
        code,
        user as User,
        constructorArgs,
        viaIR ?? false
      );
    // Save contract to database
    const savedContract = await saveContractByStudent(
      db,
      studentId,
      questionIndex,
      homeworkId,
      contractAddress,
      compiledAbi
    );
    return {
      id: savedContract.id,
      success: true,
      contractAddress,
      message: `Contract deployed successfully at ${contractAddress}`,
    };
  } catch (error) {
    return {
      success: false,
      error: error instanceof Error ? error.message : String(error),
      contractAddress: null,
    };
  }
}

// Tool 3: Deploy Solidity Contract (Vercel AI SDK)
export const deploySolidityTool = (ctx: GradingContext) =>
  tool({
    name: "deploySolidity",
    description: DEPLOY_SOLIDITY_DESCRIPTION,
    inputSchema: deploySoliditySchema,
    execute: (params) => executeDeploySolidity(params, ctx),
  });

// Schema for callContractFunction tool
export const callContractFunctionSchema = z.object({
  contractAddress: z.string().describe("The address of the deployed contract"),
  functionName: z.string().describe("The name of the function to call"),
  user: userSchema.describe("The user account to call from (user1-user6)"),
  args: z
    .array(z.any())
    .optional()
    .describe("Optional array of function arguments"),
  value: z
    .string()
    .optional()
    .describe(
      "Optional ETH value to send with the transaction (in ether, e.g., '1.5' for 1.5 ETH)"
    ),
});

// Execute function for callContractFunction tool
export async function executeCallContractFunction(
  params: z.infer<typeof callContractFunctionSchema>,
  ctx: GradingContext
) {
  const { contractAddress, functionName, user, args = [], value } = params;
  const { db } = ctx;

  try {
    const abi = await getAbiByContractAddress(db, contractAddress);
    if (!abi) {
      throw new Error(
        "ABI is not available for this contract address. Please deploy the contract first or verify the address is correct."
      );
    }
    const result = await callSolidityFunction(
      contractAddress,
      functionName,
      abi,
      user as User,
      args,
      value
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
}

// Tool 4: Call Contract Function (Vercel AI SDK)
export const callContractFunctionTool = (ctx: GradingContext) =>
  tool({
    name: "callContractFunction",
    description: CALL_CONTRACT_FUNCTION_DESCRIPTION,
    inputSchema: callContractFunctionSchema,
    execute: (params) => executeCallContractFunction(params, ctx),
  });

// Schema for getContractEvents tool
export const getContractEventsSchema = z.object({
  contractAddress: z.string().describe("The address of the deployed contract"),
  eventName: z
    .string()
    .optional()
    .describe(
      "Optional event name to filter by (e.g., 'Transfer', 'Approval')"
    ),
});

// Execute function for getContractEvents tool
export async function executeGetContractEvents(
  params: z.infer<typeof getContractEventsSchema>,
  ctx: GradingContext
) {
  const { contractAddress, eventName } = params;
  const { db } = ctx;

  try {
    const abi = await getAbiByContractAddress(db, contractAddress);
    if (!abi) {
      throw new Error("ABI is not available for this contract address.");
    }
    const events = await getEventsFromContract(contractAddress, abi, eventName);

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
}

// Tool 5: Get Contract Events (Vercel AI SDK)
export const getContractEventsTool = (ctx: GradingContext) =>
  tool({
    name: "getContractEvents",
    description: GET_CONTRACT_EVENTS_DESCRIPTION,
    inputSchema: getContractEventsSchema,
    execute: (params) => executeGetContractEvents(params, ctx),
  });

// Schema for listContractFunctions tool
export const listContractFunctionsSchema = z.object({
  contractAddress: z.string().describe("The address of the deployed contract"),
});

// Execute function for listContractFunctions tool
export async function executeListContractFunctions(
  params: z.infer<typeof listContractFunctionsSchema>,
  ctx: GradingContext
) {
  const { contractAddress } = params;
  const { db } = ctx;

  try {
    // Use getAbiByContractAddress for direct lookup by contract address
    const abi = await getAbiByContractAddress(db, contractAddress);
    if (!abi) {
      return {
        success: false,
        error:
          "ABI is not available. Please deploy the contract first or check the contract address.",
        functions: [],
        stateVariables: [],
      };
    }

    const parsedAbi = JSON.parse(abi);
    const allFunctions = parsedAbi.filter(
      (item: any) => item.type === "function"
    );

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

    return {
      success: true,
      contractAddress,
      functions,
      stateVariables,
      functionCount: functions.length,
      stateVariableCount: stateVariables.length,
    };
  } catch (error) {
    return {
      success: false,
      error: error instanceof Error ? error.message : String(error),
      functions: [],
      stateVariables: [],
    };
  }
}

// Tool 6: List Contract Functions (Vercel AI SDK)
export const listContractFunctionsTool = (ctx: GradingContext) =>
  tool({
    name: "listContractFunctions",
    description: LIST_CONTRACT_FUNCTIONS_DESCRIPTION,
    inputSchema: listContractFunctionsSchema,
    execute: (params) => executeListContractFunctions(params, ctx),
  });

// Execute function for gradeQuestion tool
export async function executeGradeQuestion(
  params: z.infer<typeof gradeQuestionSchema>,
  ctx: GradingContext,
  spec: Homework
) {
  const { index, score, feedback, action = "replace" } = params;

  // check the index is valid
  if (index < 0 || index >= spec.questions.length) {
    throw new Error(`Invalid index: ${index}`);
  }

  const maxPoints = spec.questions[index]!.totalPoints;
  const currentGradedQuestion = await getStudentQuestionByIndex(
    ctx.db,
    ctx.studentId,
    index,
    ctx.homeworkId
  );
  if (!currentGradedQuestion) {
    throw new Error(`Graded question not found for index: ${index}`);
  }
  let currentScore = currentGradedQuestion?.score ?? 0;
  let currentFeedback = currentGradedQuestion?.feedback ?? "";

  switch (action) {
    case "append":
      currentScore += score;
      currentFeedback += `\n${feedback}`;
      break;
    case "replace":
      currentScore = score;
      currentFeedback = feedback;
      break;
    case "deduct":
      currentScore -= score;
      currentFeedback += `\n${feedback}`;
      break;
  }

  // check if the score is greater than the total points available for the question
  if (currentScore > maxPoints) {
    throw new Error(
      `Score is greater than the total points available for the question: ${currentScore} > ${maxPoints}`
    );
  }

  // Update grade in database
  await updateGrade(
    ctx.db,
    ctx.studentId,
    index,
    ctx.homeworkId,
    currentScore,
    currentFeedback
  );

  // Count total graded questions
  const totalGraded = await countGradedQuestions(
    ctx.db,
    ctx.studentId,
    ctx.homeworkId
  );

  return `Question ${index} graded successfully with score ${currentScore}/${maxPoints}. Total graded questions: ${totalGraded}`;
}

// Grade question tool (Vercel AI SDK)
export const gradeQuestionTool = (ctx: GradingContext, spec: Homework) =>
  tool({
    name: "gradeQuestion",
    description: GRADE_QUESTION_DESCRIPTION,
    inputSchema: gradeQuestionSchema,
    execute: (params) => executeGradeQuestion(params, ctx, spec),
  });
