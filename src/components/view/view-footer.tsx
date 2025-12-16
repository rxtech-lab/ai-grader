import { Box, Text } from "ink";

interface ViewFooterProps {
  hint?: string;
}

export function ViewFooter({ hint }: ViewFooterProps) {
  return (
    <Box borderStyle="single" borderColor="gray" paddingX={1}>
      <Text dimColor>
        ESC to go back{hint && ` | ${hint}`}
      </Text>
    </Box>
  );
}
