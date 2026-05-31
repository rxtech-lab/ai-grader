import React from "react";
import { render } from "ink";
import { SimpleGrader } from "./src/simple-grader";
import { MODELS, DEFAULT_MODEL_KEY, findModel } from "./src/models";

// ---------------------------------------------------------------------------
// Model selection
// ---------------------------------------------------------------------------
// By default the model is chosen interactively in the TUI. You can skip the
// picker by passing a key on the CLI or via .env:
//   bun start --model codex      (or -m codex, --model=codex)
//   GRADING_MODEL=codex
// List the available models:
//   bun start --list-models
// ---------------------------------------------------------------------------

function printModels() {
  console.log("Available grading models (--model <key>):\n");
  for (const { key, description } of MODELS) {
    const marker = key === DEFAULT_MODEL_KEY ? " (default)" : "";
    console.log(`  ${key.padEnd(14)} ${description}${marker}`);
  }
}

if (process.argv.includes("--list-models")) {
  printModels();
  process.exit(0);
}

/** Resolve a CLI/env model key, or undefined to let the TUI pick. */
function resolveModelKey(): string | undefined {
  const argv = process.argv.slice(2);
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--model" || arg === "-m") return argv[i + 1] ?? "";
    if (arg?.startsWith("--model=")) return arg.slice("--model=".length);
  }
  return process.env.GRADING_MODEL || undefined;
}

const initialModelKey = resolveModelKey();

if (initialModelKey !== undefined && !findModel(initialModelKey)) {
  console.error(`Unknown model "${initialModelKey}".\n`);
  printModels();
  process.exit(1);
}

// Render the Ink app. If no key was given, SimpleGrader shows the model picker.
render(React.createElement(SimpleGrader, { initialModelKey }));
