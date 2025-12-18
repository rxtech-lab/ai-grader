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
  // Extract filename from path and remove file extension
  const filename =
    filePath
      .split("/")
      .pop()
      ?.replace(/\.[^.]+$/, "") || "";

  // Split by _ - first part is name, second part is student id
  const [name, studentId] = filename.split("_");

  if (!name || !studentId) {
    throw new Error(
      `Invalid filename format: ${filename}. Expected format: Name_StudentId.<ext>`
    );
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
  // Check if the path contains glob characters
  const hasGlob = /[*?\[]/.test(folderPath);

  let cwd: string;
  let pattern: string;

  if (hasGlob) {
    // Find the last directory separator before any glob character
    const firstGlobIndex = folderPath.search(/[*?\[]/);
    const lastSepBeforeGlob = folderPath.lastIndexOf("/", firstGlobIndex);

    if (lastSepBeforeGlob === -1) {
      cwd = ".";
      pattern = folderPath;
    } else {
      cwd = folderPath.slice(0, lastSepBeforeGlob);
      pattern = folderPath.slice(lastSepBeforeGlob + 1);
    }
  } else {
    cwd = folderPath;
    pattern = "**/*.pdf";
  }

  const glob = new Bun.Glob(pattern);
  const submissions: Submission[] = [];

  for await (const file of glob.scan({ cwd, absolute: true })) {
    const student = parseStudentInfo(file);
    submissions.push({
      student: student,
      filePath: file,
    });
  }

  return submissions;
};
