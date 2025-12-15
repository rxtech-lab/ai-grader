import { Spinner } from "@inkjs/ui";
import { Box, Text } from "ink";

export function LoadingView() {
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
