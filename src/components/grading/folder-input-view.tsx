import { TextInput } from "@inkjs/ui";
import { Box, Text } from "ink";

interface FolderInputViewProps {
  homeworkTitle: string;
  error: string | null;
  onSubmit: (value: string) => void;
}

export function FolderInputView({
  homeworkTitle,
  error,
  onSubmit,
}: FolderInputViewProps) {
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
    </Box>
  );
}
