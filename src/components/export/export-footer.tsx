import { Box, Text } from "ink";

interface ExportFooterProps {
  hint?: string;
  showEsc?: boolean;
}

export function ExportFooter({ hint, showEsc = true }: ExportFooterProps) {
  return (
    <Box>
      <Text dimColor>
        {showEsc && "ESC to go back"}
        {showEsc && hint && " | "}
        {hint}
      </Text>
    </Box>
  );
}
