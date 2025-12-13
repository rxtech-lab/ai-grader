import {
  homeworkSchema,
  type Homework,
  type Student,
  type Submission,
} from "./schema";

export const readHomeworkSpec = async (filePath: string): Promise<Homework> => {
  const file = Bun.file(filePath);
  const content = await file.text();
  const homework = homeworkSchema.parse(content);
  return homework;
};

export const parseStudentInfo = (filePath: string): Student => {
  // split the file path by _ and first part is the name, second part is the student id
  const [name, studentId] = filePath.split("_");

  if (!name || !studentId) {
    throw new Error(`Invalid file path: ${filePath}`);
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
