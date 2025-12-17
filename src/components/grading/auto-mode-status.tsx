import { Box, Text } from "ink";

interface AutoModeStatusProps {
  isAutoMode: boolean;
  countdown?: number;
}

export function AutoModeStatus({ isAutoMode, countdown }: AutoModeStatusProps) {
  return (
    <Box marginTop={1} borderStyle="single" borderColor="gray" paddingX={1}>
      <Text>
        Mode:{" "}
        {isAutoMode ? (
          <Text color="green" bold>
            Auto
          </Text>
        ) : (
          <Text color="yellow" bold>
            Manual
          </Text>
        )}
        {" | "}
        <Text dimColor>Shift+Tab to switch</Text>
        {isAutoMode && countdown !== undefined && countdown > 0 && (
          <Text color="cyan"> | Moving to next in {countdown}s...</Text>
        )}
      </Text>
    </Box>
  );
}
