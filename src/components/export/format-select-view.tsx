import { Box, Text } from "ink";
import SelectInput from "ink-select-input";
import { useExportContext } from "../../hooks/use-export-context";
import { ExportFooter } from "./export-footer";
import type { ExportFormat } from "../../lib/exporters";

interface FormatItem {
  label: string;
  value: ExportFormat;
}

export function FormatSelectView() {
  const { selectedHomework, exportScope, setExportFormat, setState } =
    useExportContext();

  const items: FormatItem[] = [
    { label: "CSV (.csv)", value: "csv" },
    { label: "Excel (.xlsx)", value: "excel" },
  ];

  const handleSelect = (item: FormatItem) => {
    setExportFormat(item.value);
    setState("preview");
  };

  const scopeLabel =
    exportScope === "graded_only" ? "All graded students" : "All students";

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        EXPORT GRADES
      </Text>
      <Box marginTop={1} flexDirection="column">
        <Text>
          Homework: {selectedHomework?.title} ({selectedHomework?.totalPoints}{" "}
          pts)
        </Text>
        <Text>Scope: {scopeLabel}</Text>
      </Box>
      <Box marginTop={1}>
        <Text>Select export format:</Text>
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
