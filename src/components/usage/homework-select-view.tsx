import { Box, Text, useInput } from "ink";
import SelectInput from "ink-select-input";
import { useState, useEffect } from "react";
import { useAppContext } from "../../hooks/use-app-context";
import { useUsageContext } from "../../hooks/use-usage-context";
import { getAllHomeworks, getTotalUsage, getHomework } from "../../db/queries";
import type { Homework } from "../../schema";

interface HomeworkItem {
  label: string;
  value: string;
}

type HomeworkRecord = Awaited<ReturnType<typeof getAllHomeworks>>[number];

interface TotalUsageData {
  totalInputTokens: number;
  totalOutputTokens: number;
  totalCacheReadTokens: number;
  totalCacheCreationTokens: number;
  totalCostUsd: number;
  count: number;
}

export function HomeworkSelectView() {
  const { dbRef, setCurrentMode } = useAppContext();
  const { setSelectedHomework, setState } = useUsageContext();
  const [homeworks, setHomeworks] = useState<HomeworkRecord[]>([]);
  const [totalUsage, setTotalUsage] = useState<TotalUsageData | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    const loadData = async () => {
      if (dbRef.current) {
        const [hws, usage] = await Promise.all([
          getAllHomeworks(dbRef.current),
          getTotalUsage(dbRef.current),
        ]);
        setHomeworks(hws);
        setTotalUsage(usage);
      }
      setLoading(false);
    };
    loadData();
  }, [dbRef]);

  // ESC to return to mode selection
  useInput((_input, key) => {
    if (key.escape) {
      setCurrentMode(null);
    }
  });

  if (!dbRef.current) {
    return <Text color="red">Database not initialized</Text>;
  }

  if (loading) {
    return <Text>Loading...</Text>;
  }

  const items: HomeworkItem[] = homeworks.map((hw) => ({
    label: `${hw.title} (${hw.totalPoints} pts)`,
    value: hw.id,
  }));

  const handleSelect = async (item: HomeworkItem) => {
    const homework = await getHomework(dbRef.current!, item.value);
    if (homework) {
      const fullHomework: Homework = homework.spec as Homework;
      setSelectedHomework(fullHomework);
      setState("student_usage");
    }
  };

  const formatCost = (cost: number) => `$${cost.toFixed(4)}`;
  const formatTokens = (tokens: number) => tokens.toLocaleString();

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        API USAGE
      </Text>

      {/* Total usage across all homeworks */}
      <Box
        marginTop={1}
        flexDirection="column"
        borderStyle="single"
        borderColor="gray"
        paddingX={1}
      >
        <Text bold>Total Usage (All Homeworks)</Text>
        {totalUsage && totalUsage.count > 0 ? (
          <Box flexDirection="column" marginTop={1}>
            <Text>
              Input Tokens: {formatTokens(totalUsage.totalInputTokens)}
            </Text>
            <Text>
              Output Tokens: {formatTokens(totalUsage.totalOutputTokens)}
            </Text>
            <Text>
              Cache Read Tokens: {formatTokens(totalUsage.totalCacheReadTokens)}
            </Text>
            <Text>
              Cache Creation Tokens:{" "}
              {formatTokens(totalUsage.totalCacheCreationTokens)}
            </Text>
            <Text bold color="green">
              Total Cost: {formatCost(totalUsage.totalCostUsd)}
            </Text>
          </Box>
        ) : (
          <Text color="yellow">No usage data recorded yet</Text>
        )}
      </Box>

      {/* Homework selection */}
      <Box marginTop={1}>
        <Text>Select a homework to view per-student usage:</Text>
      </Box>

      {items.length === 0 ? (
        <Box marginTop={1}>
          <Text color="yellow">
            No homeworks found. Grade some students first.
          </Text>
        </Box>
      ) : (
        <Box marginTop={1}>
          <SelectInput items={items} onSelect={handleSelect} />
        </Box>
      )}

      <Box marginTop={1}>
        <Text dimColor>ESC to exit</Text>
      </Box>
    </Box>
  );
}
