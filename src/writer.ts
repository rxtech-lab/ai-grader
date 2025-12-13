import type { Student, Question } from "./schema";

export const exportCsv = (
  writeHeader: boolean,
  students: Student[]
): string => {
  const lines: string[] = [];

  // Determine the max number of questions for consistent columns
  const maxQuestions = Math.max(
    0,
    ...students.map((s) => s.gradePerQuestion.length)
  );

  if (writeHeader) {
    const questionHeaders = Array.from(
      { length: maxQuestions },
      (_, i) => `Q${i + 1}`
    );
    const header = ["Name", "Student ID", ...questionHeaders, "Total Grade"];
    lines.push(header.map(escapeCSV).join(","));
  }

  for (const student of students) {
    const questionGrades = Array.from(
      { length: maxQuestions },
      (_, i) => student.gradePerQuestion[i]?.score?.toString() ?? ""
    );
    const row = [
      student.name,
      student.studentId,
      ...questionGrades,
      student.totalGrade.toString(),
    ];
    lines.push(row.map(escapeCSV).join(","));
  }

  return lines.join("\n");
};

const escapeCSV = (value: string): string => {
  if (value.includes(",") || value.includes('"') || value.includes("\n")) {
    return `"${value.replace(/"/g, '""')}"`;
  }
  return value;
};

export const appendCsv = async (
  filePath: string,
  csv: string
): Promise<void> => {
  const file = Bun.file(filePath);
  const exists = await file.exists();

  if (!exists) {
    await Bun.write(filePath, csv);
    return;
  }

  const existingContent = await file.text();
  const newContent = existingContent.endsWith("\n")
    ? existingContent + csv
    : existingContent + "\n" + csv;
  await Bun.write(filePath, newContent);
};

/**
 * Write grades to CSV file with headers
 */
export const writeGradesToCsv = async (
  students: Student[],
  questions: Question[],
  filePath: string
): Promise<void> => {
  const questionHeaders = questions.map((_, i) => `Q${i + 1}`);
  const header = ["Name", "Student ID", ...questionHeaders, "Total Grade"];
  const headerLine = header.map(escapeCSV).join(",");

  if (students.length === 0) {
    await Bun.write(filePath, headerLine + "\n");
    return;
  }

  const lines: string[] = [headerLine];
  for (const student of students) {
    const questionGrades = questions.map(
      (_, i) => student.gradePerQuestion.find((g) => g.index === i)?.score?.toString() ?? ""
    );
    const row = [
      student.name,
      student.studentId,
      ...questionGrades,
      student.totalGrade.toString(),
    ];
    lines.push(row.map(escapeCSV).join(","));
  }

  await Bun.write(filePath, lines.join("\n") + "\n");
};

/**
 * Append a single student grade to CSV file
 */
export const appendGradeToCsv = async (
  student: Student,
  questions: Question[],
  filePath: string
): Promise<void> => {
  const questionGrades = questions.map(
    (_, i) => student.gradePerQuestion.find((g) => g.index === i)?.score?.toString() ?? ""
  );
  const row = [
    student.name,
    student.studentId,
    ...questionGrades,
    student.totalGrade.toString(),
  ];
  const csv = row.map(escapeCSV).join(",");
  await appendCsv(filePath, csv);
};
