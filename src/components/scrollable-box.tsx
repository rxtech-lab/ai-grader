import { Box, Text, useInput } from "ink";
import { useState, useEffect, useMemo } from "react";

interface ScrollableBoxProps {
  content: string;
  height: number;
  title?: string;
  borderColor?: string;
  autoScroll?: boolean;
  /** Whether scroll input is active (default: true) */
  isScrollActive?: boolean;
}

export function ScrollableBox({
  content,
  height,
  title,
  borderColor = "yellow",
  autoScroll = true,
  isScrollActive = true,
}: ScrollableBoxProps) {
  const boxHeight = height;

  const lines = useMemo(() => content.split("\n"), [content]);
  const [scrollOffset, setScrollOffset] = useState(0);

  // Auto-scroll to bottom when content changes
  useEffect(() => {
    if (autoScroll) {
      const maxOffset = Math.max(0, lines.length - boxHeight + 2);
      setScrollOffset(maxOffset);
    }
  }, [lines.length, boxHeight, autoScroll]);

  // Handle scroll input
  useInput(
    (_input, key) => {
      if (key.upArrow) {
        setScrollOffset((prev) => Math.max(0, prev - 1));
      } else if (key.downArrow) {
        const maxOffset = Math.max(0, lines.length - boxHeight + 2);
        setScrollOffset((prev) => Math.min(maxOffset, prev + 1));
      } else if (key.pageUp) {
        setScrollOffset((prev) => Math.max(0, prev - boxHeight));
      } else if (key.pageDown) {
        const maxOffset = Math.max(0, lines.length - boxHeight + 2);
        setScrollOffset((prev) => Math.min(maxOffset, prev + boxHeight));
      }
    },
    { isActive: isScrollActive }
  );

  const visibleLines = lines.slice(scrollOffset, scrollOffset + boxHeight - 2);
  const showScrollIndicator = lines.length > boxHeight - 2;

  return (
    <Box
      flexDirection="column"
      borderStyle="single"
      borderColor={borderColor}
      height={boxHeight}
      flexShrink={0}
    >
      {title && (
        <Box>
          <Text bold>{title}</Text>
          {showScrollIndicator && (
            <Text dimColor>
              {" "}
              ({scrollOffset + 1}-
              {Math.min(scrollOffset + boxHeight - 2, lines.length)}/
              {lines.length} lines, ↑↓ to scroll)
            </Text>
          )}
        </Box>
      )}
      <Box flexDirection="column" flexGrow={1} overflow="hidden">
        {visibleLines.map((line, i) => (
          <Text key={scrollOffset + i} wrap="truncate">
            {line}
          </Text>
        ))}
      </Box>
    </Box>
  );
}
