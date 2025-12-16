import { Box, Text, useInput } from "ink";
import { useAppContext } from "../../hooks/use-app-context";
import { useExportContext } from "../../hooks/use-export-context";

export function DoneView() {
  const { setCurrentMode } = useAppContext();
  const {
    selectedHomework,
    exportFormat,
    exportData,
    exportedFilePath,
    exportError,
    reset,
  } = useExportContext();

  useInput((input, key) => {
    if (key.return) {
      reset();
    } else if (input === "q" || input === "Q") {
      setCurrentMode(null);
    }
  });

  const formatLabel = exportFormat === "excel" ? "Excel (.xlsx)" : "CSV (.csv)";

  if (exportError) {
    return (
      <Box flexDirection="column" padding={1}>
        <Text bold color="red">
          EXPORT FAILED
        </Text>
        <Box marginTop={1}>
          <Text color="red">Error: {exportError}</Text>
        </Box>
        <Box marginTop={1} borderStyle="single" borderColor="gray" paddingX={1}>
          <Text dimColor>Enter to try again | Q to quit</Text>
        </Box>
      </Box>
    );
  }

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="green">
        EXPORT COMPLETE ✓
      </Text>
      <Box marginTop={1}>
        <Text>Successfully exported grades!</Text>
      </Box>
      <Box marginTop={1} flexDirection="column">
        <Text>File: {exportedFilePath}</Text>
        <Text>Format: {formatLabel}</Text>
        <Text>Students exported: {exportData?.length ?? 0}</Text>
        <Text>Questions: {selectedHomework?.questions.length ?? 0}</Text>
      </Box>
      <Box marginTop={1} borderStyle="single" borderColor="gray" paddingX={1}>
        <Text dimColor>Enter to export another | Q to quit</Text>
      </Box>
    </Box>
  );
}
