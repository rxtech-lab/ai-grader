import { Box, Text } from "ink";
import SelectInput from "ink-select-input";
import { useState, useEffect } from "react";
import { useAppContext } from "../../hooks/use-app-context";
import { useExportContext } from "../../hooks/use-export-context";
import { getExportCounts } from "../../lib/exporters";
import { ExportFooter } from "./export-footer";
import type { ExportScope } from "../../lib/exporters";

interface ScopeItem {
  label: string;
  value: ExportScope;
}

export function ScopeSelectView() {
  const { dbRef } = useAppContext();
  const { selectedHomework, setExportScope, setState } = useExportContext();

  const [counts, setCounts] = useState({ gradedCount: 0, totalCount: 0 });

  // Load export counts (async)
  useEffect(() => {
    const load = async () => {
      if (!dbRef.current || !selectedHomework) {
        setCounts({ gradedCount: 0, totalCount: 0 });
        return;
      }
      const result = await getExportCounts(dbRef.current, selectedHomework.id);
      setCounts(result);
    };
    load();
  }, [dbRef, selectedHomework]);

  const items: ScopeItem[] = [
    {
      label: `Export all graded students (${counts.gradedCount} students)`,
      value: "graded_only",
    },
    {
      label: `Export all students (${counts.totalCount} students)`,
      value: "all_students",
    },
  ];

  const handleSelect = (item: ScopeItem) => {
    setExportScope(item.value);
    setState("select_format");
  };

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        EXPORT GRADES
      </Text>
      <Box marginTop={1}>
        <Text>
          Homework: {selectedHomework?.title} ({selectedHomework?.totalPoints}{" "}
          pts)
        </Text>
      </Box>
      <Box marginTop={1}>
        <Text>Select export scope:</Text>
      </Box>
      <Box marginTop={1}>
        <SelectInput items={items} onSelect={handleSelect} />
      </Box>
      <Box marginTop={1}>
        <ExportFooter hint="Enter to select" />
      </Box>
    </Box>
  );
}
