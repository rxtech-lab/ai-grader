import SelectInput from "ink-select-input";
import { useAppContext } from "../hooks/use-app-context";
import type { AppMode } from "../context/app-context";
import { Box, Text } from "ink";
import Gradient from "ink-gradient";
import BigText from "ink-big-text";

export function ModeSelector() {
  const { setCurrentMode } = useAppContext();

  const handleSelect = (item: { label: string; value: AppMode }) => {
    setCurrentMode(item.value);
  };

  return (
    <Box flexDirection="column" padding={1}>
      <Gradient name="summer">
        <BigText text="SIMPLE GRADER" />
      </Gradient>
      <Text>Select a mode:</Text>
      <SelectInput
        items={[
          { label: "Grade", value: "grade" },
          { label: "Export", value: "export" },
          { label: "View", value: "view" },
          { label: "Usage", value: "usage" },
        ]}
        onSelect={handleSelect}
      />
    </Box>
  );
}
