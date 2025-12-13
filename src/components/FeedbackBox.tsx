import React from "react";
import { Box, Text } from "ink";

interface FeedbackBoxProps {
  questionIndex: number;
  feedback: string;
}

export function FeedbackBox({ questionIndex, feedback }: FeedbackBoxProps) {
  return (
    <Box
      flexDirection="column"
      borderStyle="single"
      paddingX={1}
      marginTop={1}
    >
      <Text bold color="yellow">
        Latest Feedback (Q{questionIndex + 1})
      </Text>
      <Box marginTop={1}>
        <Text wrap="wrap">{feedback}</Text>
      </Box>
    </Box>
  );
}
