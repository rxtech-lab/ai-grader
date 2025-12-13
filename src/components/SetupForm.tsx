import React, { useState, useRef } from "react";
import { Box, Text } from "ink";
import { TextInput } from "@inkjs/ui";

interface SetupFormProps {
  onSubmit: (homeworkSpecPath: string, folderPath: string) => void;
}

export function SetupForm({ onSubmit }: SetupFormProps) {
  const [activeField, setActiveField] = useState<"homework" | "folder">("homework");
  const [homeworkError, setHomeworkError] = useState<string | null>(null);
  const [folderError, setFolderError] = useState<string | null>(null);
  const [homeworkDisplayValue, setHomeworkDisplayValue] = useState("");
  const [folderDisplayValue, setFolderDisplayValue] = useState("");
  const homeworkPathRef = useRef("");
  const folderPathRef = useRef("");

  const validateAndSubmit = async (hwPath: string, fPath: string) => {
    setHomeworkError(null);
    setFolderError(null);

    // Validate homework spec file
    const homeworkFile = Bun.file(hwPath);
    if (!(await homeworkFile.exists())) {
      setHomeworkError(`File not found: ${hwPath}`);
      setActiveField("homework");
      return;
    }

    // Validate folder path
    try {
      const stat = await Bun.$`test -d ${fPath}`.quiet();
      if (stat.exitCode !== 0) {
        setFolderError(`Folder not found: ${fPath}`);
        setActiveField("folder");
        return;
      }
    } catch {
      setFolderError(`Folder not found: ${fPath}`);
      setActiveField("folder");
      return;
    }

    onSubmit(hwPath, fPath);
  };

  const handleHomeworkChange = (value: string) => {
    homeworkPathRef.current = value;
  };

  const handleHomeworkSubmit = (value: string) => {
    homeworkPathRef.current = value;
    setHomeworkDisplayValue(value);
    setActiveField("folder");
  };

  const handleFolderChange = (value: string) => {
    folderPathRef.current = value;
  };

  const handleFolderSubmit = (value: string) => {
    folderPathRef.current = value;
    setFolderDisplayValue(value);
    validateAndSubmit(homeworkPathRef.current, value);
  };

  return (
    <Box flexDirection="column" paddingX={2} paddingY={1}>
      <Text bold color="cyan">
        HOMEWORK GRADER
      </Text>

      <Box marginTop={2} flexDirection="column">
        <Text>Enter homework spec file path:</Text>
        <Box>
          <Text color="green">{"> "}</Text>
          {activeField === "homework" ? (
            <TextInput
              onChange={handleHomeworkChange}
              onSubmit={handleHomeworkSubmit}
              placeholder="./hw2.json"
            />
          ) : (
            <Text>{homeworkDisplayValue || <Text dimColor>./hw2.json</Text>}</Text>
          )}
        </Box>
        {homeworkError && (
          <Text color="red"> {homeworkError}</Text>
        )}
      </Box>

      <Box marginTop={1} flexDirection="column">
        <Text>Enter submission folder path:</Text>
        <Box>
          <Text color="green">{"> "}</Text>
          {activeField === "folder" ? (
            <TextInput
              onChange={handleFolderChange}
              onSubmit={handleFolderSubmit}
              placeholder="./submissions"
            />
          ) : (
            <Text>{folderDisplayValue || <Text dimColor>./submissions</Text>}</Text>
          )}
        </Box>
        {folderError && (
          <Text color="red"> {folderError}</Text>
        )}
      </Box>

      <Box marginTop={2}>
        <Text color="gray">
          [Tab] Next Field  [Enter] Confirm
        </Text>
      </Box>
    </Box>
  );
}
