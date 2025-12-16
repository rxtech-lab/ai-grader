import { Box, Text, useInput } from "ink";
import TextInput from "ink-text-input";
import { useExportContext } from "../../hooks/use-export-context";
import { ExportFooter } from "./export-footer";

export function LocationInputView() {
  const {
    selectedHomework,
    exportFormat,
    exportData,
    exportPath,
    setExportPath,
    setState,
  } = useExportContext();

  const formatLabel = exportFormat === "excel" ? "Excel (.xlsx)" : "CSV (.csv)";
  const studentCount = exportData?.length ?? 0;

  const handleSubmit = (value: string) => {
    if (value.trim()) {
      setExportPath(value.trim());
    }
    setState("exporting");
  };

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        EXPORT LOCATION
      </Text>
      <Box marginTop={1} flexDirection="column">
        <Text>Homework: {selectedHomework?.title}</Text>
        <Text>Format: {formatLabel}</Text>
        <Text>Students: {studentCount}</Text>
      </Box>
      <Box marginTop={1}>
        <Text>Enter export file path:</Text>
      </Box>
      <Box marginTop={1}>
        <Text>Path: </Text>
        <TextInput value={exportPath} onChange={setExportPath} onSubmit={handleSubmit} />
      </Box>
      <Box marginTop={1}>
        <Text dimColor>(Press Enter to export with current path)</Text>
      </Box>
      <Box marginTop={1}>
        <ExportFooter hint="Enter to export" />
      </Box>
    </Box>
  );
}
