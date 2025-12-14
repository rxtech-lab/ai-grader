import React from "react";
import { render } from "ink";
import { SimpleGrader } from "./src/simple-grader";
import { createOpenRouter } from "@openrouter/ai-sdk-provider";

// Initialize the OpenRouter model
const openrouter = createOpenRouter({
  apiKey: process.env.OPENROUTER_API_KEY,
});

// Use Claude Sonnet for grading
const model = openrouter("anthropic/claude-sonnet-4");

// Render the Ink app
render(React.createElement(SimpleGrader, { model }));