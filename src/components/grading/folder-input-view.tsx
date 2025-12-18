import { Box, Text, useInput } from "ink";
import { useState } from "react";
import { PathInput } from "../path-input";

interface FolderInputViewProps {
  homeworkTitle: string;
  error: string | null;
  onSubmit: (value: string) => void;
  onExit?: () => void;
}

export function FolderInputView({
  homeworkTitle,
  error,
  onSubmit,
  onExit,
}: FolderInputViewProps) {
  const [inputValue, setInputValue] = useState("");

  useInput((_input, key) => {
    if (key.escape && onExit) {
      onExit();
    }
  });

  const handleSubmit = (value: string) => {
    onSubmit(value);
    // Clear input after submission so user starts fresh on error
    setInputValue("");
  };

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        SIMPLE GRADER
      </Text>
      <Text color="green">Loaded: {homeworkTitle}</Text>
      {error && <Text color="red">{error}</Text>}
      <Box marginTop={1}>
        <Text>Submissions folder: </Text>
        <PathInput
          value={inputValue}
          onChange={setInputValue}
          onSubmit={handleSubmit}
          placeholder="./submissions"
          showDirectoriesOnly
        />
      </Box>
      <Box marginTop={1}>
        <Text dimColor>ESC to exit</Text>
      </Box>
    </Box>
  );
}
