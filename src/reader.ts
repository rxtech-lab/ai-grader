import {
  homeworkSchema,
  type Homework,
  type Student,
  type Submission,
} from "./schema";
import { parse } from "yaml";

export const parseHomeworkSpec = (
  content: string,
  extension: string
): Homework => {
  if (extension === "json") {
    return homeworkSchema.parse(content);
  } else if (extension === "yaml" || extension === "yml") {
    return homeworkSchema.parse(parse(content));
  } else {
    throw new Error(`Invalid file extension: ${extension}`);
  }
};

export const readHomeworkSpec = async (filePath: string): Promise<Homework> => {
  const file = Bun.file(filePath);
  const extension = file.name!.split(".").pop();
  const content = await file.text();
  if (!extension) {
    throw new Error(`Invalid file path: ${filePath}`);
  }
  const homework = parseHomeworkSpec(content, extension);
  return homework;
};

export const parseStudentInfo = (filePath: string): Student => {
  // Extract filename from path and remove .pdf extension
  const filename = filePath.split("/").pop()?.replace(/\.pdf$/i, "") || "";

  // Split by _ - first part is name, second part is student id
  const [name, studentId] = filename.split("_");

  if (!name || !studentId) {
    throw new Error(`Invalid filename format: ${filename}. Expected format: Name_StudentId.pdf`);
  }

  return {
    name,
    studentId,
    gradePerQuestion: [],
    totalGrade: 0,
  };
};

export const readSubmissions = async (
  folderPath: string
): Promise<Submission[]> => {
  const glob = new Bun.Glob("**/*.pdf");
  const submissions: Submission[] = [];

  for await (const file of glob.scan({ cwd: folderPath, absolute: true })) {
    const student = parseStudentInfo(file);
    submissions.push({
      student: student,
      filePath: file,
    });
  }

  return submissions;
};
