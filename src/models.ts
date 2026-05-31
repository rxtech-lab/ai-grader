import type { LanguageModel } from "ai";
import { createOpenRouter } from "@openrouter/ai-sdk-provider";
import { claudeCode } from "ai-sdk-provider-claude-code";
import { codexCli } from "ai-sdk-provider-codex-cli";

// ---------------------------------------------------------------------------
// Model registry
// ---------------------------------------------------------------------------
// Shared by the CLI (index.ts) and the TUI model picker (ModelSelector.tsx).
// Each entry's `create()` returns a Vercel AI SDK model, or `undefined` to use
// the built-in Claude Agent SDK grading path (see src/agent/grader.ts).
// ---------------------------------------------------------------------------

const openrouter = createOpenRouter({
  apiKey: process.env.OPENROUTER_API_KEY,
});

// Sensible defaults for Codex CLI in an automated, non-interactive grading run.
const codexDefaults = {
  skipGitRepoCheck: true,
  allowNpx: true, // fall back to `npx @openai/codex` if the CLI isn't installed
  approvalMode: "on-failure",
  sandboxMode: "workspace-write",
  reasoningEffort: "medium",
} as const;

export interface ModelEntry {
  key: string;
  label: string;
  description: string;
  /** Returns the AI SDK model, or undefined to use the built-in Claude Code path. */
  create: () => LanguageModel | undefined;
}

export const MODELS: ModelEntry[] = [
  // --- Built-in (no API key; uses the Claude Agent SDK directly) ---
  {
    key: "claude-code",
    label: "Claude Code (built-in)",
    description: "Built-in Claude Agent SDK path — no API key required",
    create: () => undefined,
  },
  {
    key: "claude-opus",
    label: "Claude Opus 4 (OpenRouter)",
    description: "Anthropic Claude Opus 4 via OpenRouter",
    create: () => openrouter("anthropic/claude-opus-4"),
  },
  // --- Claude Code CLI (uses local Claude Code subscription/login) ---
  {
    key: "cc-opus",
    label: "Claude Opus (Claude Code CLI)",
    description: "Claude Opus via local Claude Code CLI",
    create: () => claudeCode("opus"),
  },
  {
    key: "cc-sonnet",
    label: "Claude Sonnet (Claude Code CLI)",
    description: "Claude Sonnet via local Claude Code CLI",
    create: () => claudeCode("sonnet"),
  },

  // --- Codex CLI (uses local OpenAI Codex CLI login / OPENAI_API_KEY) ---
  {
    key: "codex",
    label: "gpt-5.5-codex (Codex CLI)",
    description: "OpenAI gpt-5.5-codex via local Codex CLI",
    //@ts-expect-error - types are a bit out of date, but it works fine
    create: () => codexCli("gpt-5.5", codexDefaults),
  },
];

export const DEFAULT_MODEL_KEY = "claude-sonnet";

export function findModel(key: string): ModelEntry | undefined {
  return MODELS.find((m) => m.key === key);
}

/** Create the model for a key. Returns undefined for the built-in Claude Code path. */
export function createModel(key: string): LanguageModel | undefined {
  return findModel(key)?.create();
}
