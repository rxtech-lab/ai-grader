import { TextInput } from "@inkjs/ui";
import { Box, Text } from "ink";

interface SpecInputViewProps {
  error: string | null;
  onSubmit: (value: string) => void;
}

export function SpecInputView({ error, onSubmit }: SpecInputViewProps) {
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
    </Box>
  );
}
