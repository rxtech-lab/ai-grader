import { useMemo, useEffect } from "react";
import { Box, Text, useInput } from "ink";
import { useAppContext } from "../../hooks/use-app-context";
import { useExportContext } from "../../hooks/use-export-context";
import { prepareExportData } from "../../lib/exporters";
import { ExportFooter } from "./export-footer";

const { default: Table } = await import("ink-table");

export function PreviewView() {
  const { dbRef } = useAppContext();
  const {
    selectedHomework,
    exportScope,
    setExportData,
    setState,
    setExportPath,
    exportFormat,
  } = useExportContext();

  const data = useMemo(() => {
    if (!dbRef.current || !selectedHomework) return null;
    try {
      const result = prepareExportData(
        dbRef.current,
        selectedHomework.id,
        exportScope
      );
      return result;
    } catch (error) {
      console.error("Failed to prepare export data:", error);
      return null;
    }
  }, [dbRef, selectedHomework, exportScope]);

  // Update export data in context after render
  useEffect(() => {
    if (data) {
      setExportData(data.rows);
    }
  }, [data, setExportData]);

  useInput((input, key) => {
    if (key.return && data && data.rows.length > 0) {
      // Set default export path
      const ext = exportFormat === "excel" ? "xlsx" : "csv";
      const sanitizedTitle = selectedHomework!.title
        .replace(/[^a-zA-Z0-9]/g, "_")
        .toLowerCase();
      const timestamp = new Date().toISOString().split("T")[0];
      setExportPath(`./${sanitizedTitle}_grades_${timestamp}.${ext}`);
      setState("confirm_location");
    }
  });

  if (!data || data.rows.length === 0) {
    return (
      <Box flexDirection="column" padding={1}>
        <Text bold color="yellow">
          NO DATA TO EXPORT
        </Text>
        <Box marginTop={1}>
          <Text>No students found for the selected scope.</Text>
        </Box>
        <Box marginTop={1}>
          <Text dimColor>
            Try selecting "Export all students" to include students who haven't
            been graded yet.
          </Text>
        </Box>
        <Box marginTop={1}>
          <ExportFooter />
        </Box>
      </Box>
    );
  }

  // Transform data for table (show first 10 rows)
  const tableRows = data.rows.slice(0, 10);
  const tableData = tableRows.map((row) => ({
    ID:
      row.studentId.length > 13
        ? row.studentId.slice(0, 13) + ".."
        : row.studentId,
    Name:
      row.studentName.length > 16
        ? row.studentName.slice(0, 16) + ".."
        : row.studentName,
    Score: `${row.totalScore}/${row.totalPossibleScore}`,
    Final: row.finalScore.toFixed(1),
  }));

  return (
    <Box flexDirection="column" padding={1}>
      <Text bold color="cyan">
        EXPORT PREVIEW
      </Text>
      <Box marginTop={1}>
        <Text dimColor>
          Homework: {selectedHomework?.title} | {data.metadata.studentCount}{" "}
          students | {data.metadata.questionCount} questions
        </Text>
      </Box>

      <Box marginTop={1}>
        <Table data={tableData} />
      </Box>

      {data.rows.length > 10 && (
        <Text dimColor>Showing first 10 of {data.rows.length} rows...</Text>
      )}
      <Box marginTop={1}>
        <ExportFooter hint="Enter to continue" />
      </Box>
    </Box>
  );
}
