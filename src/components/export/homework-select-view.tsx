import { Box, Text, useInput } from "ink";
import SelectInput from "ink-select-input";
import { useState, useEffect } from "react";
import { useAppContext } from "../../hooks/use-app-context";
import { useExportContext } from "../../hooks/use-export-context";
import { getAllHomeworks } from "../../db/queries";
import { ExportFooter } from "./export-footer";

interface HomeworkItem {
  label: string;
  value: string;
}

type HomeworkRecord = Awaited<ReturnType<typeof getAllHomeworks>>[number];

export function HomeworkSelectView() {
  const { dbRef, setCurrentMode } = useAppContext();
  const { setSelectedHomework, setState } = useExportContext();
  const [homeworks, setHomeworks] = useState<HomeworkRecord[]>([]);

  useEffect(() => {
    const loadHomeworks = async () => {
      if (dbRef.current) {
        const hws = await getAllHomeworks(dbRef.current);
        setHomeworks(hws);
      }
    };
    loadHomeworks();
  }, [dbRef]);

  const items: HomeworkItem[] = homeworks.map((hw) => ({
    label: `${hw.title} (${hw.totalPoints} pts)`,
    value: hw.id,
  }));

  const handleSelect = (item: HomeworkItem) => {
    const hw = homeworks.find((h) => h.id === item.value);
    if (hw) {
      setSelectedHomework(hw.spec);
      setState("select_scope");
    }
  };

  useInput((_input, key) => {
    if (key.escape) {
      setCurrentMode(null);
    }
  });

  if (items.length === 0) {
    return (
      <Box flexDirection="column" padding={1}>
        <Text bold color="cyan">
          EXPORT GRADES
        </Text>
        <Box marginTop={1}>
          <Text color="yellow">
            No homeworks found. Grade some students first.
          </Text>
        </Box>
        <Box marginTop={1}>
          <ExportFooter hint="Esc to quit" showEsc={false} />
        </Box>
      </Box>
    );
  }

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        EXPORT GRADES
      </Text>
      <Box marginTop={1}>
        <Text>Select a homework to export:</Text>
      </Box>
      <Box marginTop={1}>
        <SelectInput items={items} onSelect={handleSelect} />
      </Box>
      <Box marginTop={1}>
        <ExportFooter hint="Esc to quit" showEsc={false} />
      </Box>
    </Box>
  );
}
