import { useEffect } from "react";
import { Box, Text } from "ink";
import { Spinner } from "@inkjs/ui";
import { useExportContext } from "../../hooks/use-export-context";
import { CsvExporter, ExcelExporter } from "../../lib/exporters";
import type { ExportMetadata } from "../../lib/exporters";

export function ExportingView() {
  const {
    selectedHomework,
    exportFormat,
    exportData,
    exportPath,
    setState,
    setExportedFilePath,
    setExportError,
  } = useExportContext();

  useEffect(() => {
    const doExport = async () => {
      if (!exportData || !selectedHomework || !exportPath) {
        setExportError("Missing export data or path");
        return;
      }

      try {
        const metadata: ExportMetadata = {
          homeworkId: selectedHomework.id,
          homeworkTitle: selectedHomework.title,
          homeworkTotalPoints: selectedHomework.totalPoints,
          exportedAt: new Date(),
          questionCount: selectedHomework.questions.length,
          studentCount: exportData.length,
        };

        const exporter =
          exportFormat === "excel"
            ? new ExcelExporter(exportData, metadata)
            : new CsvExporter(exportData, metadata);

        const resultPath = await exporter.export(exportPath);
        setExportedFilePath(resultPath);
        setState("done");
      } catch (error) {
        setExportError(
          error instanceof Error ? error.message : "Export failed"
        );
        setState("done");
      }
    };

    doExport();
  }, [
    exportData,
    selectedHomework,
    exportPath,
    exportFormat,
    setState,
    setExportedFilePath,
    setExportError,
  ]);

  const formatLabel = exportFormat === "excel" ? "Excel" : "CSV";

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        EXPORTING
      </Text>
      <Box marginTop={1}>
        <Spinner type="dots" />
        <Text> Exporting grades to {formatLabel}...</Text>
      </Box>
      <Box marginTop={1} flexDirection="column">
        <Text dimColor>File: {exportPath}</Text>
        <Text dimColor>Students: {exportData?.length ?? 0}</Text>
        <Text dimColor>Questions: {selectedHomework?.questions.length ?? 0}</Text>
      </Box>
    </Box>
  );
}
