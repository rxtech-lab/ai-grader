import { render } from "ink";
import React from "react";
import { SimpleGrader } from "./simple-grader";
import { createOpenRouter } from "@openrouter/ai-sdk-provider";

const openrouter = createOpenRouter({
  apiKey: process.env.OPENROUTER_API_KEY,
});

const model = openrouter("x-ai/grok-4.1-fast");

render(React.createElement(SimpleGrader, { model }));
