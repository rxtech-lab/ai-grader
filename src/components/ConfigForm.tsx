import React, { useState, useRef } from "react";
import { Box, Text, useInput } from "ink";
import { TextInput, Select } from "@inkjs/ui";

interface ConfigFormProps {
  pdfCount: number;
  onSubmit: (outputCsv: string, mode: "auto" | "manual") => void;
  onBack: () => void;
}

export function ConfigForm({ pdfCount, onSubmit, onBack }: ConfigFormProps) {
  const defaultFilename = `grades_${new Date().toISOString().split("T")[0]}.csv`;
  const [mode, setMode] = useState<"auto" | "manual">("auto");
  const [activeField, setActiveField] = useState<"csv" | "mode">("csv");
  const [csvDisplayValue, setCsvDisplayValue] = useState(defaultFilename);
  const csvRef = useRef(defaultFilename);

  useInput((input, key) => {
    if (key.escape) {
      onBack();
    }
  });

  const handleCsvChange = (value: string) => {
    csvRef.current = value;
  };

  const handleCsvSubmit = (value: string) => {
    csvRef.current = value;
    setCsvDisplayValue(value);
    setActiveField("mode");
  };

  const handleModeSelect = (value: string) => {
    setMode(value as "auto" | "manual");
    onSubmit(csvRef.current, value as "auto" | "manual");
  };

  return (
    <Box flexDirection="column" paddingX={2} paddingY={1}>
      <Text bold color="cyan">
        HOMEWORK GRADER
      </Text>

      <Box marginTop={2}>
        <Text>
          Found <Text color="green" bold>{pdfCount}</Text> PDF submissions
        </Text>
      </Box>

      <Box marginTop={2} flexDirection="column">
        <Text>Enter output CSV filename:</Text>
        <Box>
          <Text color="green">{"> "}</Text>
          {activeField === "csv" ? (
            <TextInput
              defaultValue={defaultFilename}
              onChange={handleCsvChange}
              onSubmit={handleCsvSubmit}
              placeholder={defaultFilename}
            />
          ) : (
            <Text>{csvDisplayValue}</Text>
          )}
        </Box>
      </Box>

      <Box marginTop={2} flexDirection="column">
        <Text>Select grading mode:</Text>
        {activeField === "mode" ? (
          <Select
            options={[
              { label: "Auto (grade all automatically)", value: "auto" },
              { label: "Manual (confirm each student)", value: "manual" },
            ]}
            onChange={handleModeSelect}
          />
        ) : (
          <Box flexDirection="column" marginLeft={2}>
            <Text>
              {mode === "auto" ? <Text color="cyan">●</Text> : "○"} Auto (grade all automatically)
            </Text>
            <Text>
              {mode === "manual" ? <Text color="cyan">●</Text> : "○"} Manual (confirm each student)
            </Text>
          </Box>
        )}
      </Box>

      <Box marginTop={2}>
        <Text color="gray">
          [Tab] Switch Field  [Enter] {activeField === "mode" ? "Start Grading" : "Next"}  [Esc] Back
        </Text>
      </Box>
    </Box>
  );
}
