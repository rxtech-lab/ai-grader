import type { Student } from "./schema";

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
