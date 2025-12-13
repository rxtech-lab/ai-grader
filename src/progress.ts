import { gradingProgressSchema, type GradingProgress } from "./schema";

const PROGRESS_FILE = ".grader-progress.json";

/**
 * Get the progress file path for a given folder
 */
function getProgressFilePath(folderPath: string): string {
  return `${folderPath}/${PROGRESS_FILE}`;
}

/**
 * Load grading progress from a folder
 * Returns null if no progress file exists or if it's invalid
 */
export async function loadProgress(
  folderPath: string
): Promise<GradingProgress | null> {
  const progressPath = getProgressFilePath(folderPath);
  const file = Bun.file(progressPath);

  if (!(await file.exists())) {
    return null;
  }

  try {
    const content = await file.json();
    const parsed = gradingProgressSchema.safeParse(content);
    if (parsed.success) {
      return parsed.data;
    }
    console.warn("Invalid progress file format, ignoring:", parsed.error);
    return null;
  } catch (error) {
    console.warn("Failed to read progress file:", error);
    return null;
  }
}

/**
 * Save grading progress to a folder
 */
export async function saveProgress(progress: GradingProgress): Promise<void> {
  const progressPath = getProgressFilePath(progress.folderPath);
  const updatedProgress: GradingProgress = {
    ...progress,
    lastUpdated: new Date().toISOString(),
  };
  await Bun.write(progressPath, JSON.stringify(updatedProgress, null, 2));
}

/**
 * Clear grading progress for a folder
 */
export async function clearProgress(folderPath: string): Promise<void> {
  const progressPath = getProgressFilePath(folderPath);
  const file = Bun.file(progressPath);
  if (await file.exists()) {
    await Bun.$`rm ${progressPath}`;
  }
}

/**
 * Check if a student has already been graded
 */
export function isStudentGraded(
  progress: GradingProgress | null,
  studentId: string
): boolean {
  if (!progress) return false;
  return progress.gradedStudentIds.includes(studentId);
}

/**
 * Add a graded student ID to progress and save
 */
export async function markStudentAsGraded(
  progress: GradingProgress,
  studentId: string
): Promise<GradingProgress> {
  const updatedProgress: GradingProgress = {
    ...progress,
    gradedStudentIds: [...progress.gradedStudentIds, studentId],
    lastUpdated: new Date().toISOString(),
  };
  await saveProgress(updatedProgress);
  return updatedProgress;
}

/**
 * Create initial progress for a new grading session
 */
export function createInitialProgress(
  homeworkSpecPath: string,
  folderPath: string,
  outputCsv: string,
  mode: "auto" | "manual"
): GradingProgress {
  return {
    homeworkSpecPath,
    folderPath,
    outputCsv,
    mode,
    gradedStudentIds: [],
    lastUpdated: new Date().toISOString(),
  };
}
