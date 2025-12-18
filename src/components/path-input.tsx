import { Box, Text, useInput } from "ink";
import TextInput from "ink-text-input";
import { useState, useEffect, useRef } from "react";
import { readdir } from "node:fs/promises";
import { dirname, basename, resolve } from "node:path";

interface PathInputProps {
  value?: string;
  onChange?: (value: string) => void;
  onSubmit: (value: string) => void;
  placeholder?: string;
  showDirectoriesOnly?: boolean;
}

async function getPathSuggestion(
  partialPath: string,
  showDirectoriesOnly: boolean
): Promise<string> {
  if (!partialPath) return "";

  try {
    const resolvedPath = resolve(partialPath);
    const dir = partialPath.endsWith("/")
      ? resolvedPath
      : dirname(resolvedPath);
    const prefix = partialPath.endsWith("/") ? "" : basename(resolvedPath);

    const entries = await readdir(dir, { withFileTypes: true });

    // Filter and find first matching entry
    const matches = entries.filter((entry) => {
      if (showDirectoriesOnly && !entry.isDirectory()) return false;
      return entry.name.startsWith(prefix) && entry.name !== prefix;
    });

    if (matches.length === 0) return "";

    // Sort matches to get consistent ordering
    matches.sort((a, b) => a.name.localeCompare(b.name));
    const match = matches[0]!;

    // Return the suffix to complete the path
    const suffix = match.name.slice(prefix.length);
    return match.isDirectory() ? suffix + "/" : suffix;
  } catch {
    // Directory doesn't exist or can't be read
    return "";
  }
}

export function PathInput({
  value: controlledValue,
  onChange,
  onSubmit,
  placeholder,
  showDirectoriesOnly = false,
}: PathInputProps) {
  const [internalValue, setInternalValue] = useState("");
  const [suggestion, setSuggestion] = useState("");
  const [inputKey, setInputKey] = useState(0);

  const value = controlledValue ?? internalValue;
  const setValue = (newValue: string) => {
    if (onChange) {
      onChange(newValue);
    } else {
      setInternalValue(newValue);
    }
  };

  // Debounce timer ref
  const debounceRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  // Update suggestion when value changes (debounced)
  useEffect(() => {
    let cancelled = false;

    // Clear previous debounce timer
    if (debounceRef.current) {
      clearTimeout(debounceRef.current);
    }

    // Debounce the file system lookup by 100ms
    debounceRef.current = setTimeout(() => {
      getPathSuggestion(value, showDirectoriesOnly).then((s) => {
        if (!cancelled) {
          setSuggestion(s);
        }
      });
    }, 100);

    return () => {
      cancelled = true;
      if (debounceRef.current) {
        clearTimeout(debounceRef.current);
      }
    };
  }, [value, showDirectoriesOnly]);

  // Handle Tab or Right Arrow for autocomplete
  useInput((_input, key) => {
    if ((key.tab || key.rightArrow) && suggestion) {
      const newValue = value + suggestion;
      // Hide suggestions first before applying autocomplete
      setSuggestion("");
      setValue(newValue);
      // Force TextInput to re-mount so cursor moves to end
      setInputKey((k) => k + 1);
    }
  });

  const handleChange = (newValue: string) => {
    setValue(newValue);
  };

  const handleSubmit = (submittedValue: string) => {
    onSubmit(submittedValue);
  };

  return (
    <Box>
      <TextInput
        key={inputKey}
        value={value}
        onChange={handleChange}
        onSubmit={handleSubmit}
        placeholder={placeholder}
      />
      {suggestion && <Text dimColor>{suggestion}</Text>}
    </Box>
  );
}
