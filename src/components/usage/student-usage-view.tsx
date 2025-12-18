import { Box, Text, useInput } from "ink";
import { useState, useEffect } from "react";
import { useAppContext } from "../../hooks/use-app-context";
import { useUsageContext } from "../../hooks/use-usage-context";
import {
  getUsageByHomeworkWithStudents,
  getTotalUsageByHomework,
} from "../../db/queries";

const MAX_VISIBLE_ROWS = 15;

type UsageWithStudent = Awaited<
  ReturnType<typeof getUsageByHomeworkWithStudents>
>[number];

interface TotalUsage {
  totalInputTokens: number;
  totalOutputTokens: number;
  totalCacheReadTokens: number;
  totalCacheCreationTokens: number;
  totalCostUsd: number;
  count: number;
}

export function StudentUsageView() {
  const { dbRef } = useAppContext();
  const { selectedHomework } = useUsageContext();
  const [usageData, setUsageData] = useState<UsageWithStudent[]>([]);
  const [totalUsage, setTotalUsage] = useState<TotalUsage | null>(null);
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [scrollOffset, setScrollOffset] = useState(0);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    const loadData = async () => {
      if (dbRef.current && selectedHomework) {
        const [usageRecords, total] = await Promise.all([
          getUsageByHomeworkWithStudents(dbRef.current, selectedHomework.id),
          getTotalUsageByHomework(dbRef.current, selectedHomework.id),
        ]);
        setUsageData(usageRecords);
        setTotalUsage(total);
      }
      setLoading(false);
    };
    loadData();
  }, [dbRef, selectedHomework]);

  // Auto-scroll to keep selected item visible
  useEffect(() => {
    if (selectedIndex < scrollOffset) {
      setScrollOffset(selectedIndex);
    } else if (selectedIndex >= scrollOffset + MAX_VISIBLE_ROWS) {
      setScrollOffset(selectedIndex - MAX_VISIBLE_ROWS + 1);
    }
  }, [selectedIndex, scrollOffset]);

  // Handle keyboard navigation (read-only)
  useInput((input, key) => {
    if (key.upArrow) {
      setSelectedIndex((prev) => Math.max(0, prev - 1));
    } else if (key.downArrow) {
      setSelectedIndex((prev) => Math.min(usageData.length - 1, prev + 1));
    }
  });

  if (!selectedHomework) {
    return <Text color="red">No homework selected</Text>;
  }

  if (loading) {
    return <Text>Loading usage data...</Text>;
  }

  const formatCost = (cost: number) => `$${cost.toFixed(4)}`;
  const formatTokens = (tokens: number) => tokens.toLocaleString();

  const title = `Usage - ${selectedHomework.title}`;

  // Column widths
  const COL_INDICATOR = 2;
  const COL_NAME = 16;
  const COL_INPUT = 10;
  const COL_OUTPUT = 10;
  const COL_CACHE = 10;
  const COL_COST = 10;
  const COL_MODEL = 14;

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        {title}
      </Text>

      {/* Table */}
      <Box
        marginTop={1}
        borderStyle="single"
        borderColor="gray"
        flexDirection="column"
      >
        {/* Table Header */}
        <Box>
          <Box width={COL_INDICATOR}>
            <Text> </Text>
          </Box>
          <Box width={COL_NAME}>
            <Text bold>Name</Text>
          </Box>
          <Box width={COL_INPUT}>
            <Text bold>Input</Text>
          </Box>
          <Box width={COL_OUTPUT}>
            <Text bold>Output</Text>
          </Box>
          <Box width={COL_CACHE}>
            <Text bold>Cache</Text>
          </Box>
          <Box width={COL_COST}>
            <Text bold>Cost</Text>
          </Box>
          <Box width={COL_MODEL}>
            <Text bold>Model</Text>
          </Box>
        </Box>

        {/* Table Rows */}
        {usageData.length === 0 ? (
          <Box paddingY={1} paddingX={1}>
            <Text color="yellow">No usage data for this homework</Text>
          </Box>
        ) : (
          usageData
            .slice(scrollOffset, scrollOffset + MAX_VISIBLE_ROWS)
            .map((item, i) => {
              const actualIndex = scrollOffset + i;
              const isSelected = actualIndex === selectedIndex;
              return (
                <Box key={item.usage.id}>
                  <Box width={COL_INDICATOR}>
                    <Text color={isSelected ? "cyan" : undefined}>
                      {isSelected ? ">" : " "}
                    </Text>
                  </Box>
                  <Box width={COL_NAME}>
                    <Text
                      color={isSelected ? "cyan" : undefined}
                      bold={isSelected}
                    >
                      {item.student.name.slice(0, COL_NAME - 2)}
                    </Text>
                  </Box>
                  <Box width={COL_INPUT}>
                    <Text color={isSelected ? "cyan" : undefined}>
                      {formatTokens(item.usage.inputTokens)}
                    </Text>
                  </Box>
                  <Box width={COL_OUTPUT}>
                    <Text color={isSelected ? "cyan" : undefined}>
                      {formatTokens(item.usage.outputTokens)}
                    </Text>
                  </Box>
                  <Box width={COL_CACHE}>
                    <Text color={isSelected ? "cyan" : undefined}>
                      {formatTokens(item.usage.cacheReadTokens)}
                    </Text>
                  </Box>
                  <Box width={COL_COST}>
                    <Text color={isSelected ? "cyan" : undefined}>
                      {formatCost(item.usage.totalCostUsd)}
                    </Text>
                  </Box>
                  <Box width={COL_MODEL}>
                    <Text color={isSelected ? "cyan" : undefined}>
                      {item.usage.model.slice(0, COL_MODEL - 2)}
                    </Text>
                  </Box>
                </Box>
              );
            })
        )}
      </Box>

      {/* Scroll indicator */}
      {usageData.length > MAX_VISIBLE_ROWS && (
        <Text dimColor>
          Showing {scrollOffset + 1}-
          {Math.min(scrollOffset + MAX_VISIBLE_ROWS, usageData.length)} of{" "}
          {usageData.length}
        </Text>
      )}

      {/* Total for this homework */}
      {totalUsage && totalUsage.count > 0 && (
        <Box
          marginTop={1}
          borderStyle="single"
          borderColor="green"
          paddingX={1}
        >
          <Box flexDirection="column">
            <Text bold color="green">
              Homework Total
            </Text>
            <Text>
              Input: {formatTokens(totalUsage.totalInputTokens)} | Output:{" "}
              {formatTokens(totalUsage.totalOutputTokens)} | Cache:{" "}
              {formatTokens(totalUsage.totalCacheReadTokens)} | Cost:{" "}
              {formatCost(totalUsage.totalCostUsd)}
            </Text>
          </Box>
        </Box>
      )}

      <Box marginTop={1}>
        <Text dimColor>ESC to go back | ↑↓ to scroll</Text>
      </Box>
    </Box>
  );
}
