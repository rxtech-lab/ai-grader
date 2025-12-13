import React from "react";
import { Box, Text } from "ink";
import type { Student } from "../schema";

interface StudentCardProps {
  student: Student;
  filePath?: string;
}

export function StudentCard({ student, filePath }: StudentCardProps) {
  return (
    <Box
      flexDirection="column"
      borderStyle="single"
      paddingX={1}
      marginBottom={1}
    >
      <Text bold color="cyan">
        Current Student
      </Text>
      <Box marginTop={1}>
        <Text>
          <Text bold>Name:</Text> {student.name}
        </Text>
      </Box>
      <Box>
        <Text>
          <Text bold>ID:</Text> {student.studentId}
        </Text>
      </Box>
      {filePath && (
        <Box>
          <Text>
            <Text bold>File:</Text> {filePath.split("/").pop()}
          </Text>
        </Box>
      )}
    </Box>
  );
}
