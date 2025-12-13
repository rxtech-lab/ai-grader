import { Spinner, TextInput } from "@inkjs/ui";
import type { Sandbox } from "@vercel/sandbox";
import type { LanguageModel } from "ai";
import { Box, Text, useApp, useInput } from "ink";
import { useState, useRef, useEffect } from "react";
import { createGradingSandbox, gradeSubmission } from "./grader";
import { readHomeworkSpec, readSubmissions } from "./reader";
import { initializeGradesDb, saveGrade } from "./writer";
import type {
  GradeQuestion,
  GradingEvent,
  Homework,
  Student,
  Submission,
} from "./schema";

type AppState =
  | "input_spec"
  | "input_folder"
  | "loading"
  | "grading"
  | "waiting_confirm"
  | "done";

interface SimpleGraderProps {
  model: LanguageModel;
}

export function SimpleGrader({ model }: SimpleGraderProps) {
  const { exit } = useApp();

  const [state, setState] = useState<AppState>("input_spec");
  const [specPath, setSpecPath] = useState("");
  const [folderPath, setFolderPath] = useState("");
  const [homework, setHomework] = useState<Homework | null>(null);
  const [submissions, setSubmissions] = useState<Submission[]>([]);
  const [currentIndex, setCurrentIndex] = useState(0);
  const [currentGrades, setCurrentGrades] = useState<GradeQuestion[]>([]);
  const [currentlyGradingIndex, setCurrentlyGradingIndex] = useState<
    number | undefined
  >();
  const [completedStudent, setCompletedStudent] = useState<Student | null>(
    null
  );
  const [error, setError] = useState<string | null>(null);

  const sandboxRef = useRef<Sandbox | null>(null);
  const isGradingRef = useRef(false);
  const dbPath = `grades_${new Date().toISOString().split("T")[0]}.db`;

  const currentSubmission = submissions[currentIndex];
  const totalStudents = submissions.length;

  // Trigger grading when entering grading state
  useEffect(() => {
    if (
      state === "grading" &&
      currentSubmission &&
      homework &&
      sandboxRef.current &&
      !isGradingRef.current
    ) {
      isGradingRef.current = true;
      gradeStudent(currentSubmission);
    }
  }, [state, currentIndex, currentSubmission, homework]);

  // Grade a specific student
  const gradeStudent = async (submission: Submission) => {
    if (!homework || !sandboxRef.current) return;

    setCurrentGrades([]);
    setCurrentlyGradingIndex(undefined);
    setCompletedStudent(null);

    try {
      const generator = gradeSubmission(
        submission,
        homework,
        model,
        sandboxRef.current
      );
      for await (const event of generator) {
        handleGradingEvent(event);
      }
    } catch (err) {
      setError(`Grading failed: ${err}`);
    } finally {
      isGradingRef.current = false;
    }
  };

  // Handle spec path submission
  const handleSpecSubmit = async (value: string) => {
    setSpecPath(value);
    setState("loading");
    try {
      const hw = await readHomeworkSpec(value);
      setHomework(hw);
      setState("input_folder");
    } catch (err) {
      setError(`Failed to load spec: ${err}`);
      setState("input_spec");
    }
  };

  // Handle folder path submission
  const handleFolderSubmit = async (value: string) => {
    setFolderPath(value);
    setState("loading");
    try {
      const subs = await readSubmissions(value);
      if (subs.length === 0) {
        setError("No PDF submissions found in folder");
        setState("input_folder");
        return;
      }
      setSubmissions(subs);
      initializeGradesDb(dbPath);
      sandboxRef.current = await createGradingSandbox();
      setState("grading");
      // useEffect will trigger grading once state updates
    } catch (err) {
      setError(`Failed to load submissions: ${err}`);
      setState("input_folder");
    }
  };

  // Handle grading events
  const handleGradingEvent = (event: GradingEvent) => {
    switch (event.type) {
      case "question_done":
        if (event.questionIndex !== undefined) {
          setCurrentlyGradingIndex(event.questionIndex);
        }
        if (event.questionIndex !== undefined && event.score !== undefined) {
          setCurrentGrades((prev) => [
            ...prev.filter((g) => g.index !== event.questionIndex),
            {
              index: event.questionIndex!,
              score: event.score!,
              feedback: event.feedback || "",
            },
          ]);
        }
        break;
      case "complete":
        if (event.student && homework) {
          setCompletedStudent(event.student);
          saveGrade(event.student, homework.questions, dbPath);
          setState("waiting_confirm");
        }
        break;
      case "error":
        setError(`Grading error: ${event.error?.message}`);
        break;
    }
  };

  // Handle Y/N input for moving to next student
  useInput(
    (input, key) => {
      if (state !== "waiting_confirm") return;

      if (input.toLowerCase() === "y" || key.return) {
        const nextIndex = currentIndex + 1;
        if (nextIndex >= totalStudents) {
          if (sandboxRef.current) {
            sandboxRef.current.stop();
          }
          setState("done");
        } else {
          setCurrentIndex(nextIndex);
          setState("grading");
          // useEffect will trigger grading once state updates
        }
      } else if (input.toLowerCase() === "q") {
        if (sandboxRef.current) {
          sandboxRef.current.stop();
        }
        exit();
      }
    },
    { isActive: state === "waiting_confirm" }
  );

  // Calculate max score
  const maxScore =
    homework?.questions.reduce((sum, q) => sum + q.totalPoints, 0) || 0;

  // Render based on state
  if (state === "input_spec") {
    return (
      <Box flexDirection="column" padding={1}>
        <Text bold color="cyan">
          SIMPLE GRADER
        </Text>
        {error && <Text color="red">{error}</Text>}
        <Box marginTop={1}>
          <Text>Homework spec path: </Text>
          <TextInput
            onSubmit={handleSpecSubmit}
            placeholder="./homework.yaml"
          />
        </Box>
      </Box>
    );
  }

  if (state === "input_folder") {
    return (
      <Box flexDirection="column" padding={1}>
        <Text bold color="cyan">
          SIMPLE GRADER
        </Text>
        <Text color="green">Loaded: {homework?.title}</Text>
        {error && <Text color="red">{error}</Text>}
        <Box marginTop={1}>
          <Text>Submissions folder: </Text>
          <TextInput
            onSubmit={handleFolderSubmit}
            placeholder="./submissions"
          />
        </Box>
      </Box>
    );
  }

  if (state === "loading") {
    return (
      <Box flexDirection="column" padding={1}>
        <Text bold color="cyan">
          SIMPLE GRADER
        </Text>
        <Box marginTop={1}>
          <Spinner type="dots" />
          <Text> Loading...</Text>
        </Box>
      </Box>
    );
  }

  if (state === "grading" && currentSubmission && homework) {
    const currentScore = currentGrades.reduce((sum, g) => sum + g.score, 0);
    return (
      <Box flexDirection="column" padding={1}>
        <Box
          flexDirection="row"
          alignItems="flex-start"
          justifyContent="flex-start"
          gap={1}
        >
          <Spinner type="dots" />
          <Text bold color="cyan">
            Grading Progress: {currentIndex + 1}/{totalStudents}
          </Text>
        </Box>
        <Box marginTop={1} flexDirection="column">
          <Text bold>
            Student: {currentSubmission.student.name} (
            {currentSubmission.student.studentId}) | Current score:{" "}
            {currentScore}/{maxScore}
          </Text>
          {currentGrades.length > 0 && (
            <Box marginTop={1} flexDirection="column">
              <Text>Feedback</Text>
              <Text dimColor wrap="wrap">
                {currentGrades[currentGrades.length - 1]?.feedback ??
                  "No feedback yet"}
              </Text>
            </Box>
          )}
        </Box>
      </Box>
    );
  }

  if (state === "waiting_confirm" && completedStudent && homework) {
    return (
      <Box flexDirection="column" padding={1}>
        <Text bold color="cyan">
          SIMPLE GRADER
        </Text>
        <Text dimColor>
          Progress: {currentIndex + 1}/{totalStudents}
        </Text>
        <Box marginTop={1} flexDirection="column">
          <Text bold color="green">
            Completed: {completedStudent.name}
          </Text>
          <Box marginTop={1} flexDirection="column">
            {homework.questions.map((q, i) => {
              const grade = completedStudent.gradePerQuestion.find(
                (g) => g.index === i
              );
              return (
                <Box key={i} flexDirection="column">
                  <Text>
                    {" "}
                    Q{i + 1}: {grade?.score || 0}/{q.totalPoints}
                  </Text>
                  {grade?.feedback && (
                    <Text dimColor wrap="wrap">
                      {" "}
                      {grade.feedback}
                    </Text>
                  )}
                </Box>
              );
            })}
          </Box>
          <Box marginTop={1}>
            <Text bold>
              Total: {completedStudent.totalGrade.toFixed(1)}/
              {homework.totalPoints}
            </Text>
          </Box>
          <Box marginTop={1}>
            <Text color="cyan">[Y]</Text>
            <Text> Next student </Text>
            <Text color="yellow">[Q]</Text>
            <Text> Quit</Text>
          </Box>
        </Box>
      </Box>
    );
  }

  if (state === "done") {
    return (
      <Box flexDirection="column" padding={1}>
        <Text bold color="green">
          All {totalStudents} students graded!
        </Text>
        <Text>Results saved to: {dbPath}</Text>
      </Box>
    );
  }

  return null;
}
