import { z } from "zod";

export type Question = {
  title: string;
  description: string;
  options: string[];
  answer: string;
  questions?: Question[];
  totalPoints: number;
};

export const questionSchema: z.ZodType<Question> = z.lazy(() =>
  z.object({
    title: z.string().describe("The title of the question"),
    description: z.string().describe("The description of the question"),
    options: z.array(z.string()).describe("The options for the question"),
    answer: z.string().describe("The correct answer for the question"),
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
  title: z.string(),
  description: z.string(),
  questions: z.array(questionSchema),
});

export type Homework = z.infer<typeof homeworkSchema>;

export const gradeQuestionSchema = z.object({
  index: z.number().describe("The index of the question"),
  score: z.number().describe("The score awarded for the question"),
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
