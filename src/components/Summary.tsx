import React from "react";
import { Box, Text, useInput } from "ink";
import type { Student } from "../schema";

interface SummaryProps {
  students: Student[];
  outputCsv: string;
  maxTotalScore: number;
  onExit: () => void;
}

export function Summary({ students, outputCsv, maxTotalScore, onExit }: SummaryProps) {
  useInput((input, key) => {
    if (key.return) {
      onExit();
    }
  });

  const totalStudents = students.length;
  const scores = students.map((s) => s.totalGrade);
  const averageScore = scores.reduce((sum, s) => sum + s, 0) / totalStudents;
  const averagePercent = (averageScore / maxTotalScore) * 100;

  const highest = students.reduce(
    (best, s) => (s.totalGrade > best.totalGrade ? s : best),
    students[0]!
  );
  const lowest = students.reduce(
    (worst, s) => (s.totalGrade < worst.totalGrade ? s : worst),
    students[0]!
  );

  return (
    <Box flexDirection="column" paddingX={2} paddingY={1}>
      <Text bold color="green">
        HOMEWORK GRADER - Complete!
      </Text>

      <Box marginTop={2}>
        <Text color="green">✓ Grading Complete!</Text>
      </Box>

      <Box
        flexDirection="column"
        borderStyle="single"
        paddingX={1}
        marginTop={2}
      >
        <Text bold color="cyan">
          Summary
        </Text>
        <Box marginTop={1}>
          <Text>Total Students: {totalStudents}</Text>
        </Box>
        <Box>
          <Text>
            Average Score: {averageScore.toFixed(1)}/{maxTotalScore} ({averagePercent.toFixed(1)}%)
          </Text>
        </Box>
        <Box>
          <Text>
            Highest: {highest.totalGrade}/{maxTotalScore} ({highest.name})
          </Text>
        </Box>
        <Box>
          <Text>
            Lowest: {lowest.totalGrade}/{maxTotalScore} ({lowest.name})
          </Text>
        </Box>
      </Box>

      <Box marginTop={2}>
        <Text>
          Results saved to: <Text color="green">{outputCsv}</Text>
        </Text>
      </Box>

      <Box marginTop={2}>
        <Text color="gray">[Enter] Exit</Text>
      </Box>
    </Box>
  );
}
