import { Box, Text } from "ink";

interface CompletedViewProps {
  totalStudents: number;
  dbPath: string;
}

export function CompletedView({ totalStudents, dbPath }: CompletedViewProps) {
  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="green">
        All {totalStudents} students graded!
      </Text>
      <Text>Results saved to: {dbPath}</Text>
    </Box>
  );
}
