import { TextInput } from "@inkjs/ui";
import { Box, Text, useInput } from "ink";

interface SpecInputViewProps {
  error: string | null;
  onSubmit: (value: string) => void;
  onExit?: () => void;
}

export function SpecInputView({ error, onSubmit, onExit }: SpecInputViewProps) {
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
      {error && <Text color="red">{error}</Text>}
      <Box marginTop={1}>
        <Text>Homework spec path: </Text>
        <TextInput onSubmit={onSubmit} placeholder="./homework.yaml" />
      </Box>
      <Box marginTop={1}>
        <Text dimColor>ESC to exit</Text>
      </Box>
    </Box>
  );
}
