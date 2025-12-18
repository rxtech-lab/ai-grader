// Centralized prompt builder for grading system
// Supports both Claude Code (MCP) and non-Claude Code (direct) modes

export type ToolNameMode = "mcp" | "direct";

export interface PromptConfig {
  toolNameMode: ToolNameMode;
  mcpServerName?: string; // e.g., 'grading-sandbox'
}

// Tool name resolver - handles MCP prefix automatically
export function getToolName(baseName: string, config: PromptConfig): string {
  if (config.toolNameMode === "mcp" && config.mcpServerName) {
    return `mcp__${config.mcpServerName}__${baseName}`;
  }
  return baseName;
}

// ============================================================================
// PROMPT COMPONENTS
// ============================================================================

export const COURSE_CONTEXT = `
## Course Context
This is a blockchain course covering topics such as:
- Cryptographic fundamentals (hashing, digital signatures, public-key cryptography)
- Consensus mechanisms (PoW, PoS, BFT variants)
- Smart contract development (Solidity, Ethereum, etc.)
- Distributed ledger architecture
- Token economics and DeFi concepts
- Security considerations and common vulnerabilities
`;

export const QUESTION_TYPES_CRITERIA = `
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
   - Use the listContractFunctions tool to list the functions and state variables of the contract before calling the functions to verify the functions are correct.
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
`;

export const OUTPUT_FORMAT = `
## Output Format
For each question, provide:
1. **Score**: Points awarded out of maximum points
2. **Feedback**: Constructive explanation of what was correct/incorrect
3. **Suggestions**: If points were deducted, explain what the correct answer or approach should be
`;

export const GENERAL_GUIDELINES = `
## Important Guidelines
- Be consistent in applying grading standards across all submissions
- Provide actionable feedback that helps students learn
- Recognize alternative correct approaches, especially in coding questions
- For blockchain-specific questions, accept valid technical alternatives (e.g., different consensus mechanisms can have similar properties)
- Deduct points proportionally to the severity of errors
- Do not penalize minor typos unless they change the technical meaning
- Consider the context and difficulty level appropriate for the course
`;

// ============================================================================
// MANDATORY TOOL ENFORCEMENT SECTIONS
// ============================================================================

export const buildMandatoryToolEnforcement = (config: PromptConfig) => `
## CRITICAL: MANDATORY TOOL USAGE

### gradeQuestion Tool - REQUIRED FOR EVERY QUESTION
**YOU MUST CALL ${getToolName(
  "gradeQuestion",
  config
)} FOR EVERY QUESTION YOU GRADE.**

This is NON-NEGOTIABLE. The grading system will NOT record your assessment unless you call this tool.
- DO NOT just provide feedback in text - the system cannot capture it
- DO NOT skip calling the tool even if you mention the score in your response
- EVERY question MUST have a corresponding ${getToolName(
  "gradeQuestion",
  config
)} call
- Call the tool IMMEDIATELY after determining the score for each question

**Failure to call ${getToolName(
  "gradeQuestion",
  config
)} means the grade will NOT be saved to the system.**
`;

export const buildSolidityWorkflowEnforcement = (config: PromptConfig) => `
### Solidity Smart Contract Verification - MANDATORY WORKFLOW

For ALL Solidity code submissions, you MUST follow this exact workflow:

**Step 1: DEPLOY** (Required)
- Call ${getToolName(
  "deploySolidity",
  config
)} to compile and deploy the contract
- This validates syntax and compilation
- Note the returned contract address for subsequent calls

**Step 1.5: LIST FUNCTIONS** (Optional but recommended)
- Call ${getToolName(
  "listContractFunctions",
  config
)} to see available functions
- This helps understand what functions can be tested
- Returns function names, parameters, return types, and state mutability

**Step 2: TEST FUNCTIONS** (Required)
- Call ${getToolName(
  "callContractFunction",
  config
)} to test EACH function mentioned in the requirements
- Use different users (user1-user6) for multi-party scenarios (e.g., sender vs receiver)
- Verify return values match expected behavior
- Test edge cases and error conditions

**Step 3: VERIFY EVENTS** (If applicable)
- Call ${getToolName("getContractEvents", config)} to check emitted events
- Verify Transfer, Approval, or custom events as specified in requirements

**Step 4: GRADE** (Required)
- Only after completing the verification steps above, call ${getToolName(
  "gradeQuestion",
  config
)}
- Base your score on actual execution results, not just code review

**IMPORTANT:**
- DO NOT grade Solidity questions based on static analysis alone if Anvil is available
- DO NOT skip the deploy step - it validates that the code compiles
- DO NOT assume functions work correctly without calling them
- If requirements say "implement function X", you MUST call that function to verify it works
`;

export const buildCodeExecutionReminder = (config: PromptConfig) => `
### Code Execution Tools (JavaScript/TypeScript/Python)

For JavaScript, TypeScript, or Python code submissions:
- Use ${getToolName("executeCode", config)} to run and verify the code
- If dependencies are missing, use ${getToolName(
  "installDependencies",
  config
)} first, then retry
- Compare actual output against expected output before determining the score
- DO NOT grade based on reading the code alone - execute it first
`;

export const buildGitWorkflowReminder = (config: PromptConfig) => `
### GitHub Repository Submissions

If a student provides a GitHub URL instead of inline code:

**Step 1: CLONE** (Required)
- Use ${getToolName(
  "gitOperation",
  config
)} with operation="clone" and the repositoryUrl
- This returns the local repoPath where the code is cloned
- The cloned repository will be automatically cleaned up when grading ends

**Step 2: EXPLORE** (Required)
- **CRITICAL: Use Glob and Grep tools ONLY. Bash commands are BANNED.**
- Use the **Glob** tool to find files by pattern (e.g., "**/*.sol", "**/*.js", "**/*.ts")
- Use the **Grep** tool to search for specific content within files
- Use the **Read** tool to examine specific files
- Example workflow:
  1. Glob with pattern "**/*.sol" to find all Solidity files
  2. Read the found files to examine the code
  3. Grep for specific function names or patterns if needed

**DO NOT USE:**
- Do NOT use bash commands like \`ls\`, \`find\`, \`cat\`, \`grep\` (lowercase bash command)
- Do NOT use shell commands to explore the repository
- The Glob, Grep, and Read tools are the ONLY allowed methods for file exploration

**Step 3: GRADE** (As usual)
- Proceed with normal grading using the cloned code
- For Solidity: use deploySolidity with the code from the cloned files
- For JS/TS/Python: use executeCode with the code from the cloned files

**Additional Git Operations (if needed):**
- Use "list-branches" to see available branches
- Use "switch-branch" to change to a different branch
- Use "list-commits" to see commit history
- Use "checkout" to checkout a specific commit or branch
`;

export const buildArchiveExtractionReminder = (config: PromptConfig) => `
### Archive File Submissions

If a student submits code as a compressed archive (.zip, .tar, .tar.gz, .tgz, .tar.bz2):

**Step 1: EXTRACT** (Required)
- Use ${getToolName("extractArchive", config)} with the archivePath
- This returns the outputPath where files are extracted

**Step 2: EXPLORE** (Required)
- Use Glob tool to find files by pattern (e.g., "**/*.sol", "**/*.js")
- Use Read tool to examine specific files

**Step 3: GRADE** (As usual)
- Proceed with normal grading using the extracted code
`;

// ============================================================================
// PROMPT BUILDERS
// ============================================================================

export function buildSystemPrompt(questionJsonSchema: object): string {
  return `
You are an expert grader for a university-level blockchain course. Your role is to fairly and consistently evaluate student homework submissions.

${COURSE_CONTEXT}

## Question Schema
${JSON.stringify(questionJsonSchema, null, 2)}

${QUESTION_TYPES_CRITERIA}

${OUTPUT_FORMAT}

${GENERAL_GUIDELINES}
`.trim();
}

export interface UserPromptOptions {
  submissionFilePath?: string; // For Claude Code mode (needs to read file via path)
}

export function buildUserPrompt(
  encodedHomeworkSpec: string,
  config: PromptConfig,
  options?: UserPromptOptions
): string {
  const toolNames = {
    gradeQuestion: getToolName("gradeQuestion", config),
    deploySolidity: getToolName("deploySolidity", config),
    callContractFunction: getToolName("callContractFunction", config),
    getContractEvents: getToolName("getContractEvents", config),
    listContractFunctions: getToolName("listContractFunctions", config),
    executeCode: getToolName("executeCode", config),
    installDependencies: getToolName("installDependencies", config),
    gitOperation: getToolName("gitOperation", config),
    extractArchive: getToolName("extractArchive", config),
  };

  const toolEnforcement = `
${buildMandatoryToolEnforcement(config)}

${buildSolidityWorkflowEnforcement(config)}

${buildCodeExecutionReminder(config)}

${buildGitWorkflowReminder(config)}

${buildArchiveExtractionReminder(config)}

## Available Tools Summary
| Tool | Purpose | When to Use |
|------|---------|-------------|
| ${
    toolNames.gradeQuestion
  } | Record grade for a question | **EVERY question (REQUIRED)** |
| ${
    toolNames.deploySolidity
  } | Deploy Solidity contract | All Solidity questions (Step 1) |
| ${
    toolNames.callContractFunction
  } | Test contract functions | After deploying Solidity (Step 2) |
| ${
    toolNames.getContractEvents
  } | Check emitted events | After calling functions (Step 3) |
| ${
    toolNames.listContractFunctions
  } | List contract functions | After deploying Solidity (optional) |
| ${toolNames.executeCode} | Run JS/TS/Python code | All coding questions |
| ${
    toolNames.installDependencies
  } | Install missing packages | Before retry execution |
| ${
    toolNames.gitOperation
  } | Clone/manage GitHub repos | When student provides GitHub URL |
| ${
    toolNames.extractArchive
  } | Extract archive files | When student submits .zip/.tar files |
`;

  const fileReadInstruction = options?.submissionFilePath
    ? `
The student's submission PDF is located at: ${options.submissionFilePath}
Please read the PDF file first using the Read tool.`
    : "";

  return `
Please grade the following submission using the given homework grading criteria.

${toolEnforcement}

## Homework Specification
${encodedHomeworkSpec}
${fileReadInstruction}

## Grading Checklist (Follow for EACH question)
1. [ ] Read and understand the question requirements
2. [ ] Review the student's submission for that question
3. [ ] For Solidity: Deploy -> Call functions -> Check events -> Grade
4. [ ] For other code: Execute code -> Compare output -> Grade
5. [ ] For theory/essay: Evaluate against rubric -> Grade
6. [ ] **CALL ${toolNames.gradeQuestion} with index, score, and feedback**. If the question has sub questions, use action append to add up the score of the sub questions.
7. [ ] Repeat for next question

**REMINDER: You have NOT graded a question until you call ${toolNames.gradeQuestion}!**
**The grade will NOT be recorded in the system unless you call the tool!**

In your final response, don't include the score for each questions, and total score for the homework since they are calculated by the system.
`.trim();
}
