import { z } from "zod";

export type Question = {
  title: string;
  description: string;
  options?: string[];
  answer?: string;
  questions?: Question[];
  totalPoints: number;
};

export const questionSchema: z.ZodType<Question> = z.lazy(() =>
  z.object({
    title: z.string().describe("The title of the question"),
    description: z.string().describe("The description of the question"),
    options: z
      .array(z.string())
      .describe("The options for the question")
      .optional(),
    answer: z
      .string()
      .describe("The correct answer for the question")
      .optional(),
    totalPoints: z
      .number()
      .describe("The total points available for the question"),
    questions: z
      .array(questionSchema)
      .describe("The sub questions of the question")
      .optional(),
  })
);

export const homeworkSchema = z.object({
  id: z.string().describe("The id of the homework"),
  title: z.string(),
  description: z.string(),
  questions: z.array(questionSchema),
  totalPoints: z.number(),
});

export type Homework = z.infer<typeof homeworkSchema>;

export const gradeQuestionSchema = z.object({
  index: z.number().describe("The index of the question"),
  score: z.number().describe("The score awarded for the question"),
  action: z
    .enum(["append", "replace", "deduct"])
    .describe(
      "The action to take for the question. For sub questions, use action append to add up the score of the sub questions."
    )
    .optional(),
  feedback: z.string().describe("The feedback for the question"),
});

export type GradeQuestion = z.infer<typeof gradeQuestionSchema>;

export const studentSchema = z.object({
  name: z.string(),
  studentId: z.string(),
  gradePerQuestion: z.array(gradeQuestionSchema),
  totalGrade: z.number(),
});

export type Student = z.infer<typeof studentSchema>;

export const submissionSchema = z.object({
  student: studentSchema,
  filePath: z.string(),
});

export type Submission = z.infer<typeof submissionSchema>;

// Usage data for API consumption tracking
export interface Usage {
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheCreationTokens: number;
  totalCostUsd: number;
  model: string;
}

// Grading Event Types for streaming grading progress
export type GradingEventType =
  | "start" // Grading started for a student
  | "question_start" // Started grading a question
  | "question_done" // Question graded with score
  | "text_delta" // Text streaming chunk
  | "tool_use_call" // Tool use call
  | "tool_use_result" // Tool use result
  | "tool_input_delta" // Tool input JSON delta (streaming)
  | "usage" // API usage data
  | "complete" // All questions graded
  | "error"; // Error occurred

export interface GradingEvent {
  type: GradingEventType;
  questionIndex?: number;
  score?: number;
  maxPoints?: number;
  feedback?: string;
  toolUseCall?: {
    id: string;
    name: string;
    args: Record<string, unknown>;
  };
  toolUseResult?: {
    id: string;
    name: string;
    result: unknown;
    isError?: boolean;
  };
  toolInputDelta?: {
    id: string;
    partialJson: string;
  };
  textDelta?: string;
  student?: Student;
  usage?: Usage;
  error?: Error;
}

// Message types for UI display
export type GradingMessageType = "text" | "tool_call" | "tool_result";

export interface GradingMessage {
  id: string;
  type: GradingMessageType;
  // For text messages
  content?: string;
  // For tool calls
  toolName?: string;
  toolCallId?: string;
  toolInput?: Record<string, unknown>;
  // For tool results
  toolResult?: unknown;
  isError?: boolean;
  // Timestamp for ordering
  timestamp: number;
}

// Progress tracking types for resume functionality
export interface GradingProgress {
  homeworkSpecPath: string;
  folderPath: string;
  outputDb: string;
  mode: "auto" | "manual";
  gradedStudentIds: string[];
  lastUpdated: string;
}

export const gradingProgressSchema = z
  .object({
    homeworkSpecPath: z.string(),
    folderPath: z.string(),
    outputDb: z.string().optional(),
    mode: z.enum(["auto", "manual"]),
    gradedStudentIds: z.array(z.string()),
    lastUpdated: z.string(),
  })
  .transform((data) => ({
    ...data,
    outputDb: data.outputDb ?? "",
  }));
