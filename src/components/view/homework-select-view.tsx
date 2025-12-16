import { Box, Text, useInput } from "ink";
import SelectInput from "ink-select-input";
import { useAppContext } from "../../hooks/use-app-context";
import { useViewContext } from "../../hooks/use-view-context";
import { getAllHomeworks, getHomework } from "../../db/queries";
import type { Homework } from "../../schema";

interface HomeworkItem {
  label: string;
  value: string;
}

export function HomeworkSelectView() {
  const { dbRef, setCurrentMode } = useAppContext();
  const { setSelectedHomework, setState } = useViewContext();

  // ESC to return to mode selection
  useInput((_input, key) => {
    if (key.escape) {
      setCurrentMode(null);
    }
  });

  if (!dbRef.current) {
    return <Text color="red">Database not initialized</Text>;
  }

  const homeworks = getAllHomeworks(dbRef.current);

  if (homeworks.length === 0) {
    return (
      <Box flexDirection="column" padding={1}>
        <Text bold>View Grades</Text>
        <Text color="yellow">No homeworks found in the database.</Text>
        <Text dimColor>Grade some submissions first to view grades.</Text>
      </Box>
    );
  }

  const items: HomeworkItem[] = homeworks.map((hw) => ({
    label: `${hw.title} (${hw.totalPoints} pts)`,
    value: hw.id,
  }));

  const handleSelect = (item: HomeworkItem) => {
    const homework = getHomework(dbRef.current!, item.value);
    if (homework) {
      // Parse the spec JSON to get the full Homework object
      const fullHomework: Homework = homework.spec as Homework;
      setSelectedHomework(fullHomework);
      setState("student_list");
    }
  };

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">View Grades</Text>
      <Text>Select a homework to view:</Text>
      <Box marginTop={1}>
        <SelectInput items={items} onSelect={handleSelect} />
      </Box>
      <Box marginTop={1}>
        <Text dimColor>ESC to exit</Text>
      </Box>
    </Box>
  );
}
