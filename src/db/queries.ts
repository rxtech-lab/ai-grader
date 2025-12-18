import { eq, and, desc, sql, inArray, like, or } from "drizzle-orm";
import type { DB } from "./index";
import {
  students,
  homeworks,
  questions,
  gradedQuestions,
  contracts,
  usage,
  type NewStudent,
  type NewHomework,
  type NewQuestion,
  type NewGradedQuestion,
  type NewContract,
  type GradedQuestion,
  homeworkFeedback,
} from "./schema";
import type { Homework, Student as StudentType } from "../schema";

// ============================================================================
// POLLING-BASED SUBSCRIPTION FOR GRADED QUESTION CHANGES
// ============================================================================

export interface GradedQuestionChangeEvent {
  type: "created" | "updated" | "deleted";
  gradedQuestion: GradedQuestion;
  studentId: string;
  homeworkId: string;
  questionIndex: number;
}

interface GradeSnapshot {
  score: number;
  feedback: string | null;
  gradedAt: Date | null;
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

export async function* subscribeToGradedQuestion(
  db: DB,
  studentId: string,
  homeworkId: string,
  signal?: AbortSignal,         
  pollIntervalMs: number = 3000
): AsyncGenerator<GradedQuestionChangeEvent> {
  // Track previous state for comparison
  let previousGrades = new Map<number, GradeSnapshot>();

  // Initial fetch to establish baseline
  const initialGrades = await getStudentGrades(db, studentId, homeworkId);
  for (const { gradedQuestion, question } of initialGrades) {
    previousGrades.set(question.index, {
      score: gradedQuestion.score,
      feedback: gradedQuestion.feedback,
      gradedAt: gradedQuestion.gradedAt,
    });
  }

  // Polling loop
  while (!signal?.aborted) {
    await sleep(pollIntervalMs);
    if (signal?.aborted) break;

    const currentGrades = await getStudentGrades(db, studentId, homeworkId);
    const currentMap = new Map<number, GradeSnapshot>();

    // Detect created and updated
    for (const { gradedQuestion, question } of currentGrades) {
      const prev = previousGrades.get(question.index);
      const current: GradeSnapshot = {
        score: gradedQuestion.score,
        feedback: gradedQuestion.feedback,
        gradedAt: gradedQuestion.gradedAt,
      };

      if (!prev) {
        // New grade created
        yield {
          type: "created",
          gradedQuestion,
          studentId,
          homeworkId,
          questionIndex: question.index,
        };
      } else if (
        prev.score !== current.score ||
        prev.feedback !== current.feedback ||
        prev.gradedAt?.getTime() !== current.gradedAt?.getTime()
      ) {
        // Grade updated
        yield {
          type: "updated",
          gradedQuestion,
          studentId,
          homeworkId,
          questionIndex: question.index,
        };
      }

      currentMap.set(question.index, current);
    }

    // Detect deleted (grades that existed before but not now)
    for (const [index] of previousGrades) {
      if (!currentMap.has(index)) {
        // Find the old grade for the deleted event
        const oldGrades = await getStudentGrades(db, studentId, homeworkId);
        const deletedGrade = oldGrades.find((g) => g.question.index === index);
        if (deletedGrade) {
          yield {
            type: "deleted",
            gradedQuestion: deletedGrade.gradedQuestion,
            studentId,
            homeworkId,
            questionIndex: index,
          };
        }
      }
    }

    previousGrades = currentMap;
  }
}

// ============================================================================
// STUDENTS CRUD
// ============================================================================

export async function createStudent(db: DB, studentId: string, name: string) {
  return db.insert(students).values({ studentId, name }).returning().get();
}

export async function getStudent(db: DB, studentId: string) {
  return db
    .select()
    .from(students)
    .where(eq(students.studentId, studentId))
    .get();
}

export async function getAllStudents(db: DB) {
  return db.select().from(students).all();
}

export async function updateStudent(
  db: DB,
  studentId: string,
  data: Partial<Omit<NewStudent, "studentId">>
) {
  return db
    .update(students)
    .set(data)
    .where(eq(students.studentId, studentId))
    .returning()
    .get();
}

export async function deleteStudent(db: DB, studentId: string) {
  return db
    .delete(students)
    .where(eq(students.studentId, studentId))
    .returning()
    .get();
}

export async function upsertStudent(db: DB, studentId: string, name: string) {
  return db
    .insert(students)
    .values({ studentId, name })
    .onConflictDoUpdate({
      target: students.studentId,
      set: { name },
    })
    .returning()
    .get();
}

// ============================================================================
// HOMEWORKS CRUD
// ============================================================================

export async function createHomework(db: DB, homeworkSpec: Homework) {
  // Insert homework
  const homework = await db
    .insert(homeworks)
    .values({
      id: homeworkSpec.id,
      title: homeworkSpec.title,
      description: homeworkSpec.description,
      totalPoints: homeworkSpec.totalPoints,
      spec: homeworkSpec,
    })
    .returning()
    .get();

  // Create questions from spec (top-level only)
  for (let i = 0; i < homeworkSpec.questions.length; i++) {
    const q = homeworkSpec.questions[i]!;
    await db
      .insert(questions)
      .values({
        homeworkId: homeworkSpec.id,
        index: i,
        title: q.title,
        possibleScore: q.totalPoints,
      })
      .run();
  }

  return homework;
}

export async function getHomework(db: DB, homeworkId: string) {
  return db.select().from(homeworks).where(eq(homeworks.id, homeworkId)).get();
}

export async function getAllHomeworks(db: DB) {
  return db.select().from(homeworks).all();
}

export async function updateHomework(
  db: DB,
  homeworkId: string,
  data: Partial<Omit<NewHomework, "id">>
) {
  return db
    .update(homeworks)
    .set(data)
    .where(eq(homeworks.id, homeworkId))
    .returning()
    .get();
}

export async function deleteHomework(db: DB, homeworkId: string) {
  // Questions and graded_questions will cascade delete
  return db
    .delete(homeworks)
    .where(eq(homeworks.id, homeworkId))
    .returning()
    .get();
}

export async function upsertHomework(db: DB, homeworkSpec: Homework) {
  // Check if homework exists
  const existing = await getHomework(db, homeworkSpec.id);

  if (existing) {
    // Update homework metadata
    await db
      .update(homeworks)
      .set({
        title: homeworkSpec.title,
        description: homeworkSpec.description,
        totalPoints: homeworkSpec.totalPoints,
        spec: homeworkSpec,
      })
      .where(eq(homeworks.id, homeworkSpec.id))
      .run();

    // Get existing questions to preserve graded_questions (cascade delete protection)
    const existingQuestions = await getQuestionsByHomework(db, homeworkSpec.id);

    // Update or insert questions without deleting existing ones
    for (let i = 0; i < homeworkSpec.questions.length; i++) {
      const q = homeworkSpec.questions[i]!;
      const existingQ = existingQuestions.find((eq) => eq.index === i);

      if (existingQ) {
        // Update existing question
        await db
          .update(questions)
          .set({ title: q.title, possibleScore: q.totalPoints })
          .where(eq(questions.id, existingQ.id))
          .run();
      } else {
        // Insert new question
        await db
          .insert(questions)
          .values({
            homeworkId: homeworkSpec.id,
            index: i,
            title: q.title,
            possibleScore: q.totalPoints,
          })
          .run();
      }
    }

    // Delete questions that no longer exist in the spec (index >= new count)
    for (const existingQ of existingQuestions) {
      if (existingQ.index >= homeworkSpec.questions.length) {
        await db.delete(questions).where(eq(questions.id, existingQ.id)).run();
      }
    }

    return (await getHomework(db, homeworkSpec.id))!;
  }

  return createHomework(db, homeworkSpec);
}

// ============================================================================
// QUESTIONS CRUD
// ============================================================================

export async function createQuestion(
  db: DB,
  homeworkId: string,
  index: number,
  title: string,
  possibleScore: number
) {
  return db
    .insert(questions)
    .values({ homeworkId, index, title, possibleScore })
    .returning()
    .get();
}

export async function getQuestion(db: DB, questionId: number) {
  return db.select().from(questions).where(eq(questions.id, questionId)).get();
}

export async function getQuestionsByHomework(db: DB, homeworkId: string) {
  return db
    .select()
    .from(questions)
    .where(eq(questions.homeworkId, homeworkId))
    .orderBy(questions.index)
    .all();
}

export async function getQuestionByHomeworkAndIndex(
  db: DB,
  homeworkId: string,
  index: number
) {
  return db
    .select()
    .from(questions)
    .where(
      and(eq(questions.homeworkId, homeworkId), eq(questions.index, index))
    )
    .get();
}

export async function updateQuestion(
  db: DB,
  questionId: number,
  data: Partial<Omit<NewQuestion, "id">>
) {
  return db
    .update(questions)
    .set(data)
    .where(eq(questions.id, questionId))
    .returning()
    .get();
}

export async function deleteQuestion(db: DB, questionId: number) {
  return db
    .delete(questions)
    .where(eq(questions.id, questionId))
    .returning()
    .get();
}

// ============================================================================
// GRADED QUESTIONS CRUD
// ============================================================================

export async function createGradedQuestion(
  db: DB,
  studentId: string,
  questionId: number,
  score: number = 0,
  feedback: string = ""
) {
  return db
    .insert(gradedQuestions)
    .values({ studentId, questionId, score, feedback })
    .returning()
    .get();
}

export async function getGradedQuestion(db: DB, id: number) {
  return db
    .select()
    .from(gradedQuestions)
    .where(eq(gradedQuestions.id, id))
    .get();
}

export async function getGradedQuestionsByStudent(db: DB, studentId: string) {
  return db
    .select()
    .from(gradedQuestions)
    .where(eq(gradedQuestions.studentId, studentId))
    .all();
}

export async function getGradedQuestionsByHomework(db: DB, homeworkId: string) {
  return db
    .select({
      gradedQuestion: gradedQuestions,
      question: questions,
    })
    .from(gradedQuestions)
    .innerJoin(questions, eq(gradedQuestions.questionId, questions.id))
    .where(eq(questions.homeworkId, homeworkId))
    .all();
}

export async function getGradedQuestionByStudentAndQuestion(
  db: DB,
  studentId: string,
  questionId: number
) {
  return db
    .select()
    .from(gradedQuestions)
    .where(
      and(
        eq(gradedQuestions.studentId, studentId),
        eq(gradedQuestions.questionId, questionId)
      )
    )
    .get();
}

export async function updateGradedQuestion(
  db: DB,
  id: number,
  data: Partial<Omit<NewGradedQuestion, "id">>
) {
  return db
    .update(gradedQuestions)
    .set(data)
    .where(eq(gradedQuestions.id, id))
    .returning()
    .get();
}

export async function deleteGradedQuestion(db: DB, id: number) {
  return db
    .delete(gradedQuestions)
    .where(eq(gradedQuestions.id, id))
    .returning()
    .get();
}

/**
 * Delete all graded questions for a student in a specific homework.
 * Used when regrading a student to clear existing grades first.
 */
export async function deleteStudentGradesForHomework(
  db: DB,
  studentId: string,
  homeworkId: string
) {
  const homeworkQuestions = await getQuestionsByHomework(db, homeworkId);
  const questionIds = homeworkQuestions.map((q) => q.id);

  if (questionIds.length === 0) return [];

  return db
    .delete(gradedQuestions)
    .where(
      and(
        eq(gradedQuestions.studentId, studentId),
        inArray(gradedQuestions.questionId, questionIds)
      )
    )
    .returning()
    .all();
}

// ============================================================================
// CONTRACTS CRUD
// ============================================================================

export async function createContract(
  db: DB,
  gradedQuestionId: number,
  address: string,
  abi: string
) {
  return db
    .insert(contracts)
    .values({ gradedQuestionId, address, abi })
    .returning()
    .get();
}

export async function getContract(db: DB, contractId: number) {
  return db.select().from(contracts).where(eq(contracts.id, contractId)).get();
}

export async function getContractsByGradedQuestion(
  db: DB,
  gradedQuestionId: number
) {
  return db
    .select()
    .from(contracts)
    .where(eq(contracts.gradedQuestionId, gradedQuestionId))
    .orderBy(desc(contracts.id)) // Use id for consistent ordering (auto-increment)
    .all();
}

export async function updateContract(
  db: DB,
  contractId: number,
  data: Partial<Omit<NewContract, "id">>
) {
  return db
    .update(contracts)
    .set(data)
    .where(eq(contracts.id, contractId))
    .returning()
    .get();
}

export async function deleteContract(db: DB, contractId: number) {
  return db
    .delete(contracts)
    .where(eq(contracts.id, contractId))
    .returning()
    .get();
}

// ============================================================================
// COMPOSITE QUERIES
// ============================================================================

/**
 * Create all graded_questions for a student based on homework spec with initial score=0
 */
export async function createQuestionsForStudent(
  db: DB,
  homework: Homework,
  student: StudentType
) {
  // Ensure student exists
  await upsertStudent(db, student.studentId, student.name);

  // Get all questions for this homework
  const homeworkQuestions = await getQuestionsByHomework(db, homework.id);

  // Create graded questions for each question with score=0
  const created: Array<typeof gradedQuestions.$inferSelect> = [];
  for (const q of homeworkQuestions) {
    // Check if already exists
    const existing = await getGradedQuestionByStudentAndQuestion(
      db,
      student.studentId,
      q.id
    );
    if (!existing) {
      const gq = await createGradedQuestion(db, student.studentId, q.id, 0, "");
      created.push(gq);
    } else {
      created.push(existing);
    }
  }

  return created;
}

/**
 * Get students who have grades for a specific homework (with their grades)
 */
export async function getStudentsWithGrades(db: DB, homeworkId: string) {
  const result = await db
    .select({
      student: students,
      gradedQuestion: gradedQuestions,
      question: questions,
    })
    .from(students)
    .innerJoin(
      gradedQuestions,
      eq(students.studentId, gradedQuestions.studentId)
    )
    .innerJoin(questions, eq(gradedQuestions.questionId, questions.id))
    .where(eq(questions.homeworkId, homeworkId))
    .all();

  // Group by student
  const studentMap = new Map<
    string,
    {
      student: typeof students.$inferSelect;
      grades: Array<{
        questionIndex: number;
        score: number;
        feedback: string | null;
        possibleScore: number;
      }>;
    }
  >();

  for (const row of result) {
    if (!studentMap.has(row.student.studentId)) {
      studentMap.set(row.student.studentId, {
        student: row.student,
        grades: [],
      });
    }
    studentMap.get(row.student.studentId)!.grades.push({
      questionIndex: row.question.index,
      score: row.gradedQuestion.score,
      feedback: row.gradedQuestion.feedback,
      possibleScore: row.question.possibleScore,
    });
  }

  return Array.from(studentMap.values());
}

/**
 * Update a specific grade by student/question index
 */
export async function updateGrade(
  db: DB,
  studentId: string,
  questionIndex: number,
  homeworkId: string,
  score: number,
  feedback: string
) {
  // Find the question
  const question = await getQuestionByHomeworkAndIndex(
    db,
    homeworkId,
    questionIndex
  );
  if (!question) {
    throw new Error(
      `Question not found: homework=${homeworkId}, index=${questionIndex}`
    );
  }

  // Find the graded question
  const gradedQuestion = await getGradedQuestionByStudentAndQuestion(
    db,
    studentId,
    question.id
  );
  if (!gradedQuestion) {
    throw new Error(
      `Graded question not found: student=${studentId}, question=${question.id}`
    );
  }

  return updateGradedQuestion(db, gradedQuestion.id, {
    score,
    feedback,
    gradedAt: new Date(),
  });
}

/**
 * Count how many questions have been graded for a student on a homework
 * (questions where gradedAt is not null)
 */
export async function countGradedQuestions(
  db: DB,
  studentId: string,
  homeworkId: string
): Promise<number> {
  const result = await db
    .select({ count: sql<number>`count(*)` })
    .from(gradedQuestions)
    .innerJoin(questions, eq(gradedQuestions.questionId, questions.id))
    .where(
      and(
        eq(gradedQuestions.studentId, studentId),
        eq(questions.homeworkId, homeworkId),
        sql`${gradedQuestions.gradedAt} IS NOT NULL`
      )
    )
    .get();

  return result?.count ?? 0;
}

/**
 * Get grade for a student on a question
 * @param db - The database connection
 * @param studentId - The ID of the student
 * @param questionIndex - The index of the question
 * @param homeworkId - The ID of the homework
 * @returns The grade for the student on the question
 */
export async function getStudentQuestionByIndex(
  db: DB,
  studentId: string,
  questionIndex: number,
  homeworkId: string
): Promise<GradedQuestion | null> {
  const question = await getQuestionByHomeworkAndIndex(
    db,
    homeworkId,
    questionIndex
  );
  if (!question) {
    return null;
  }

  const gradedQuestion = await getGradedQuestionByStudentAndQuestion(
    db,
    studentId,
    question.id
  );
  return gradedQuestion ?? null;
}

/**
 * Get all grades for a student on a homework
 */
export async function getStudentGrades(
  db: DB,
  studentId: string,
  homeworkId: string
) {
  return db
    .select({
      gradedQuestion: gradedQuestions,
      question: questions,
    })
    .from(gradedQuestions)
    .innerJoin(questions, eq(gradedQuestions.questionId, questions.id))
    .where(
      and(
        eq(gradedQuestions.studentId, studentId),
        eq(questions.homeworkId, homeworkId)
      )
    )
    .orderBy(questions.index)
    .all();
}

/**
 * Calculate: (sum of scores / sum of possible scores) * homework.totalPoints
 */
export async function calculateStudentTotalScore(
  db: DB,
  studentId: string,
  homeworkId: string
): Promise<number> {
  const homework = await getHomework(db, homeworkId);
  if (!homework) {
    throw new Error(`Homework not found: ${homeworkId}`);
  }

  const grades = await getStudentGrades(db, studentId, homeworkId);
  if (grades.length === 0) {
    return 0;
  }

  const sumScores = grades.reduce((sum, g) => sum + g.gradedQuestion.score, 0);
  const sumPossible = grades.reduce(
    (sum, g) => sum + g.question.possibleScore,
    0
  );

  if (sumPossible === 0) {
    return 0;
  }

  return (sumScores / sumPossible) * homework.totalPoints;
}

/**
 * Calculate totals for all students with grades for a homework
 */
export async function calculateAllStudentsTotalScores(
  db: DB,
  homeworkId: string
) {
  const studentsWithGrades = await getStudentsWithGrades(db, homeworkId);
  const homework = await getHomework(db, homeworkId);

  if (!homework) {
    throw new Error(`Homework not found: ${homeworkId}`);
  }

  return studentsWithGrades.map((sw) => {
    const sumScores = sw.grades.reduce((sum, g) => sum + g.score, 0);
    const sumPossible = sw.grades.reduce((sum, g) => sum + g.possibleScore, 0);
    const totalScore =
      sumPossible === 0 ? 0 : (sumScores / sumPossible) * homework.totalPoints;

    return {
      student: sw.student,
      grades: sw.grades,
      totalScore,
    };
  });
}

// ============================================================================
// CONTRACT/ABI QUERIES
// ============================================================================

/**
 * Save deployed contract
 */
export async function saveContract(
  db: DB,
  gradedQuestionId: number,
  address: string,
  abi: string
) {
  return createContract(db, gradedQuestionId, address, abi);
}

/**
 * Get most recent contract for a question
 */
export async function getLatestContract(db: DB, gradedQuestionId: number) {
  return db
    .select()
    .from(contracts)
    .where(eq(contracts.gradedQuestionId, gradedQuestionId))
    .orderBy(desc(contracts.id)) // Use id for consistent ordering (auto-increment)
    .limit(1)
    .get();
}

/**
 * Get ABI for contract interactions (from most recent contract)
 */
export async function getContractAbi(
  db: DB,
  gradedQuestionId: number
): Promise<string | null> {
  const contract = await getLatestContract(db, gradedQuestionId);
  return contract?.abi ?? null;
}

/**
 * Get gradedQuestionId by studentId, questionIndex, and homeworkId
 */
export async function getGradedQuestionId(
  db: DB,
  studentId: string,
  questionIndex: number,
  homeworkId: string
): Promise<number | null> {
  const question = await getQuestionByHomeworkAndIndex(
    db,
    homeworkId,
    questionIndex
  );
  if (!question) return null;

  const gradedQuestion = await getGradedQuestionByStudentAndQuestion(
    db,
    studentId,
    question.id
  );
  return gradedQuestion?.id ?? null;
}

/**
 * Get ABI by studentId, questionIndex, and homeworkId
 */
export async function getContractAbiByStudent(
  db: DB,
  studentId: string,
  questionIndex: number,
  homeworkId: string
): Promise<string | null> {
  const gradedQuestionId = await getGradedQuestionId(
    db,
    studentId,
    questionIndex,
    homeworkId
  );
  if (!gradedQuestionId) return null;
  return getContractAbi(db, gradedQuestionId);
}

/**
 * Save contract by studentId, questionIndex, and homeworkId
 */
export async function saveContractByStudent(
  db: DB,
  studentId: string,
  questionIndex: number,
  homeworkId: string,
  address: string,
  abi: string
) {
  const gradedQuestionId = await getGradedQuestionId(
    db,
    studentId,
    questionIndex,
    homeworkId
  );
  if (!gradedQuestionId) {
    throw new Error(
      `Graded question not found for student=${studentId}, questionIndex=${questionIndex}, homework=${homeworkId}`
    );
  }
  return saveContract(db, gradedQuestionId, address, abi);
}

/**
 * Get contract address for contract interactions (from most recent contract)
 */
export async function getLatestContractAddress(
  db: DB,
  gradedQuestionId: number
): Promise<string | null> {
  const contract = await getLatestContract(db, gradedQuestionId);
  return contract?.address ?? null;
}

/**
 * Get ABI by contract address directly
 */
export async function getAbiByContractAddress(
  db: DB,
  contractAddress: string
): Promise<string | null> {
  const contract = await db
    .select()
    .from(contracts)
    .where(eq(contracts.address, contractAddress))
    .get();
  return contract?.abi ?? null;
}

// ============================================================================
// HOMEWORK FEEDBACK CRUD
// ============================================================================

export async function updateHomeworkFeedback(
  db: DB,
  id: number,
  feedback: string
) {
  return db
    .update(homeworkFeedback)
    .set({ feedback })
    .where(eq(homeworkFeedback.id, id))
    .returning()
    .get();
}

export async function createHomeworkFeedback(
  db: DB,
  studentId: string,
  homeworkId: string,
  feedback: string
) {
  const existing = await getHomeworkFeedback(db, studentId, homeworkId);
  if (existing) {
    return updateHomeworkFeedback(db, existing.id, feedback);
  }
  return db
    .insert(homeworkFeedback)
    .values({ studentId, homeworkId, feedback })
    .returning()
    .get();
}

export async function getHomeworkFeedback(
  db: DB,
  studentId: string,
  homeworkId: string
) {
  return db
    .select()
    .from(homeworkFeedback)
    .where(
      and(
        eq(homeworkFeedback.studentId, studentId),
        eq(homeworkFeedback.homeworkId, homeworkId)
      )
    )
    .get();
}

/**
 * Check if all questions have been graded for a student on a homework
 * (all questions have gradedAt not null)
 */
export async function isAllQuestionsGraded(
  db: DB,
  studentId: string,
  homeworkId: string
): Promise<boolean> {
  const totalQuestions = (await getQuestionsByHomework(db, homeworkId)).length;
  if (totalQuestions === 0) {
    return false;
  }

  const gradedCount = await countGradedQuestions(db, studentId, homeworkId);

  return gradedCount === totalQuestions;
}

/**
 * Search students with grades for a homework, optionally filtering by name or studentId
 * Uses SQL LIKE for partial matching
 */
export async function searchStudentsWithGrades(
  db: DB,
  homeworkId: string,
  searchQuery?: string
) {
  const baseQuery = db
    .select({
      student: students,
      gradedQuestion: gradedQuestions,
      question: questions,
    })
    .from(students)
    .innerJoin(
      gradedQuestions,
      eq(students.studentId, gradedQuestions.studentId)
    )
    .innerJoin(questions, eq(gradedQuestions.questionId, questions.id))
    .where(eq(questions.homeworkId, homeworkId));

  let result;
  if (searchQuery && searchQuery.trim()) {
    const pattern = `%${searchQuery.trim()}%`;
    result = await db
      .select({
        student: students,
        gradedQuestion: gradedQuestions,
        question: questions,
      })
      .from(students)
      .innerJoin(
        gradedQuestions,
        eq(students.studentId, gradedQuestions.studentId)
      )
      .innerJoin(questions, eq(gradedQuestions.questionId, questions.id))
      .where(
        and(
          eq(questions.homeworkId, homeworkId),
          or(like(students.name, pattern), like(students.studentId, pattern))
        )
      )
      .all();
  } else {
    result = await baseQuery.all();
  }

  // Group by student (same as getStudentsWithGrades)
  const studentMap = new Map<
    string,
    {
      student: typeof students.$inferSelect;
      grades: Array<{
        questionIndex: number;
        score: number;
        feedback: string | null;
        possibleScore: number;
        gradedAt: Date | null;
      }>;
    }
  >();

  for (const row of result) {
    if (!studentMap.has(row.student.studentId)) {
      studentMap.set(row.student.studentId, {
        student: row.student,
        grades: [],
      });
    }
    studentMap.get(row.student.studentId)!.grades.push({
      questionIndex: row.question.index,
      score: row.gradedQuestion.score,
      feedback: row.gradedQuestion.feedback,
      possibleScore: row.question.possibleScore,
      gradedAt: row.gradedQuestion.gradedAt,
    });
  }

  return Array.from(studentMap.values());
}

// ============================================================================
// USAGE CRUD
// ============================================================================

export interface UsageData {
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheCreationTokens: number;
  totalCostUsd: number;
  model: string;
}

/**
 * Create or update usage record for a student on a homework
 */
export async function upsertUsage(
  db: DB,
  studentId: string,
  homeworkId: string,
  data: UsageData
) {
  const existing = await getUsage(db, studentId, homeworkId);
  if (existing) {
    return db
      .update(usage)
      .set({
        inputTokens: data.inputTokens,
        outputTokens: data.outputTokens,
        cacheReadTokens: data.cacheReadTokens,
        cacheCreationTokens: data.cacheCreationTokens,
        totalCostUsd: data.totalCostUsd,
        model: data.model,
      })
      .where(eq(usage.id, existing.id))
      .returning()
      .get();
  }
  return db
    .insert(usage)
    .values({
      studentId,
      homeworkId,
      inputTokens: data.inputTokens,
      outputTokens: data.outputTokens,
      cacheReadTokens: data.cacheReadTokens,
      cacheCreationTokens: data.cacheCreationTokens,
      totalCostUsd: data.totalCostUsd,
      model: data.model,
    })
    .returning()
    .get();
}

/**
 * Get usage for a student on a homework
 */
export async function getUsage(db: DB, studentId: string, homeworkId: string) {
  return db
    .select()
    .from(usage)
    .where(
      and(eq(usage.studentId, studentId), eq(usage.homeworkId, homeworkId))
    )
    .get();
}

/**
 * Get all usage records for a homework
 */
export async function getUsageByHomework(db: DB, homeworkId: string) {
  return db.select().from(usage).where(eq(usage.homeworkId, homeworkId)).all();
}

/**
 * Get total usage aggregated for a homework
 */
export async function getTotalUsageByHomework(db: DB, homeworkId: string) {
  const result = await db
    .select({
      totalInputTokens: sql<number>`sum(${usage.inputTokens})`,
      totalOutputTokens: sql<number>`sum(${usage.outputTokens})`,
      totalCacheReadTokens: sql<number>`sum(${usage.cacheReadTokens})`,
      totalCacheCreationTokens: sql<number>`sum(${usage.cacheCreationTokens})`,
      totalCostUsd: sql<number>`sum(${usage.totalCostUsd})`,
      count: sql<number>`count(*)`,
    })
    .from(usage)
    .where(eq(usage.homeworkId, homeworkId))
    .get();

  return {
    totalInputTokens: result?.totalInputTokens ?? 0,
    totalOutputTokens: result?.totalOutputTokens ?? 0,
    totalCacheReadTokens: result?.totalCacheReadTokens ?? 0,
    totalCacheCreationTokens: result?.totalCacheCreationTokens ?? 0,
    totalCostUsd: result?.totalCostUsd ?? 0,
    count: result?.count ?? 0,
  };
}

/**
 * Delete usage record
 */
export async function deleteUsage(
  db: DB,
  studentId: string,
  homeworkId: string
) {
  return db
    .delete(usage)
    .where(
      and(eq(usage.studentId, studentId), eq(usage.homeworkId, homeworkId))
    )
    .returning()
    .get();
}

/**
 * Get total usage aggregated across ALL homeworks
 */
export async function getTotalUsage(db: DB) {
  const result = await db
    .select({
      totalInputTokens: sql<number>`sum(${usage.inputTokens})`,
      totalOutputTokens: sql<number>`sum(${usage.outputTokens})`,
      totalCacheReadTokens: sql<number>`sum(${usage.cacheReadTokens})`,
      totalCacheCreationTokens: sql<number>`sum(${usage.cacheCreationTokens})`,
      totalCostUsd: sql<number>`sum(${usage.totalCostUsd})`,
      count: sql<number>`count(*)`,
    })
    .from(usage)
    .get();

  return {
    totalInputTokens: result?.totalInputTokens ?? 0,
    totalOutputTokens: result?.totalOutputTokens ?? 0,
    totalCacheReadTokens: result?.totalCacheReadTokens ?? 0,
    totalCacheCreationTokens: result?.totalCacheCreationTokens ?? 0,
    totalCostUsd: result?.totalCostUsd ?? 0,
    count: result?.count ?? 0,
  };
}

/**
 * Get all usage records for a homework with student info joined
 */
export async function getUsageByHomeworkWithStudents(
  db: DB,
  homeworkId: string
) {
  return db
    .select({
      usage: usage,
      student: students,
    })
    .from(usage)
    .innerJoin(students, eq(usage.studentId, students.studentId))
    .where(eq(usage.homeworkId, homeworkId))
    .all();
}
