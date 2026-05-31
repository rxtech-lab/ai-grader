import SelectInput from "ink-select-input";
import { Box, Text } from "ink";
import Gradient from "ink-gradient";
import BigText from "ink-big-text";
import { MODELS, type ModelEntry } from "../models";

interface ModelSelectorProps {
  /** Called with the chosen model key. */
  onSelect: (key: string) => void;
  /** Highlight this key initially. */
  initialKey?: string;
}

export function ModelSelector({ onSelect, initialKey }: ModelSelectorProps) {
  const items = MODELS.map((m: ModelEntry) => ({
    label: m.label,
    value: m.key,
  }));
  const initialIndex = Math.max(
    0,
    items.findIndex((i) => i.value === initialKey)
  );

  return (
    <Box flexDirection="column" padding={1}>
      <Gradient name="summer">
        <BigText text="SIMPLE GRADER" />
      </Gradient>
      <Text>Select a model for grading:</Text>
      <SelectInput
        items={items}
        initialIndex={initialIndex}
        onSelect={(item) => onSelect(item.value)}
      />
    </Box>
  );
}
