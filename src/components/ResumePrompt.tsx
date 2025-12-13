import React from "react";
import { Box, Text } from "ink";
import { Select } from "@inkjs/ui";
import type { GradingProgress } from "../schema";

interface ResumePromptProps {
  progress: GradingProgress;
  totalStudents: number;
  onResume: () => void;
  onStartFresh: () => void;
}

export function ResumePrompt({
  progress,
  totalStudents,
  onResume,
  onStartFresh,
}: ResumePromptProps) {
  const handleSelect = (value: string) => {
    if (value === "resume") {
      onResume();
    } else {
      onStartFresh();
    }
  };

  const lastUpdated = new Date(progress.lastUpdated).toLocaleString();
  const gradedCount = progress.gradedStudentIds.length;

  return (
    <Box flexDirection="column" paddingX={2} paddingY={1}>
      <Text bold color="cyan">
        HOMEWORK GRADER
      </Text>

      <Box marginTop={2}>
        <Text color="yellow" bold>
          Previous grading session found!
        </Text>
      </Box>

      <Box marginTop={1} flexDirection="column">
        <Text>
          <Text bold>Folder:</Text> {progress.folderPath}
        </Text>
        <Text>
          <Text bold>Progress:</Text> {gradedCount}/{totalStudents} students graded
        </Text>
        <Text>
          <Text bold>Last graded:</Text> {lastUpdated}
        </Text>
      </Box>

      <Box marginTop={2} flexDirection="column">
        <Select
          options={[
            { label: "Resume from where you left off", value: "resume" },
            { label: "Start fresh (overwrite progress)", value: "fresh" },
          ]}
          onChange={handleSelect}
        />
      </Box>

      <Box marginTop={2}>
        <Text color="gray">[Enter] Continue</Text>
      </Box>
    </Box>
  );
}
