import { TextInput } from "@inkjs/ui";
import { Box, Text, useInput } from "ink";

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
  useInput((_input, key) => {
    if (key.escape && onExit) {
      onExit();
    }
  });

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        SIMPLE GRADER
      </Text>
      <Text color="green">Loaded: {homeworkTitle}</Text>
      {error && <Text color="red">{error}</Text>}
      <Box marginTop={1}>
        <Text>Submissions folder: </Text>
        <TextInput onSubmit={onSubmit} placeholder="./submissions" />
      </Box>
      <Box marginTop={1}>
        <Text dimColor>ESC to exit</Text>
      </Box>
    </Box>
  );
}
