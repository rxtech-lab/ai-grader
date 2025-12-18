import { describe, it, expect, beforeEach, afterEach } from "bun:test";
import { render, cleanup } from "ink-testing-library";
import { PathInput } from "./path-input";
import { mkdir, writeFile, rm } from "node:fs/promises";
import { join } from "node:path";
import { tmpdir } from "node:os";

// Strip ANSI escape codes from string for testing
const stripAnsi = (str: string) =>
  str.replace(/\x1B\[[0-9;]*[a-zA-Z]/g, "");

// Test directory for file system tests
let testDir: string;

beforeEach(async () => {
  // Create a unique temp directory for each test
  testDir = join(tmpdir(), `path-input-test-${Date.now()}`);
  await mkdir(testDir, { recursive: true });

  // Create test files and directories
  await mkdir(join(testDir, "src"), { recursive: true });
  await mkdir(join(testDir, "scripts"), { recursive: true });
  await writeFile(join(testDir, "package.json"), "{}");
  await writeFile(join(testDir, "README.md"), "# Test");
  await writeFile(join(testDir, "src", "index.ts"), "");
  await writeFile(join(testDir, "src", "utils.ts"), "");
});

afterEach(async () => {
  cleanup();
  // Clean up test directory
  await rm(testDir, { recursive: true, force: true });
});

describe("PathInput", () => {
  it("renders with placeholder", () => {
    const { lastFrame } = render(
      <PathInput onSubmit={() => {}} placeholder="./test.txt" />
    );

    expect(stripAnsi(lastFrame()!)).toContain("./test.txt");
  });

  it("renders with controlled value", () => {
    const { lastFrame } = render(
      <PathInput
        value="./my-file.txt"
        onChange={() => {}}
        onSubmit={() => {}}
      />
    );

    expect(stripAnsi(lastFrame()!)).toContain("./my-file.txt");
  });

  it("calls onSubmit when enter is pressed", async () => {
    let submittedValue = "";
    const { stdin } = render(
      <PathInput
        onSubmit={(value) => {
          submittedValue = value;
        }}
      />
    );

    // Type a path
    stdin.write("./test");
    await new Promise((resolve) => setTimeout(resolve, 50));

    // Press enter
    stdin.write("\r");
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(submittedValue).toBe("./test");
  });

  it("shows suggestion for matching path", async () => {
    const { lastFrame, stdin } = render(<PathInput onSubmit={() => {}} />);

    // Type partial path that should match "package.json"
    stdin.write(testDir + "/pack");
    await new Promise((resolve) => setTimeout(resolve, 200));

    const frame = stripAnsi(lastFrame()!);
    expect(frame).toContain("age.json");
  });

  it("completes suggestion on Tab key", async () => {
    let submittedValue = "";
    const { stdin } = render(
      <PathInput
        onSubmit={(v) => {
          submittedValue = v;
        }}
      />
    );

    // Type partial path
    stdin.write(testDir + "/pack");
    await new Promise((resolve) => setTimeout(resolve, 200));

    // Press Tab to autocomplete
    stdin.write("\t");
    await new Promise((resolve) => setTimeout(resolve, 100));

    // Press Enter to submit
    stdin.write("\r");
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(submittedValue).toContain("package.json");
  });

  it("completes suggestion on Right Arrow key", async () => {
    let submittedValue = "";
    const { stdin } = render(
      <PathInput
        onSubmit={(v) => {
          submittedValue = v;
        }}
      />
    );

    // Type partial path
    stdin.write(testDir + "/README");
    await new Promise((resolve) => setTimeout(resolve, 200));

    // Press Right Arrow (escape sequence) to autocomplete
    stdin.write("\x1B[C");
    await new Promise((resolve) => setTimeout(resolve, 100));

    // Press Enter to submit
    stdin.write("\r");
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(submittedValue).toContain("README.md");
  });

  it("shows directory suggestion with trailing slash", async () => {
    const { lastFrame, stdin } = render(<PathInput onSubmit={() => {}} />);

    // Type partial directory name
    stdin.write(testDir + "/sr");
    await new Promise((resolve) => setTimeout(resolve, 200));

    const frame = stripAnsi(lastFrame()!);
    expect(frame).toContain("c/");
  });

  it("filters to directories only when showDirectoriesOnly is true", async () => {
    const { lastFrame, stdin } = render(
      <PathInput onSubmit={() => {}} showDirectoriesOnly />
    );

    // Type partial path - should not suggest "package.json"
    stdin.write(testDir + "/");
    await new Promise((resolve) => setTimeout(resolve, 200));

    const frame = stripAnsi(lastFrame()!);
    // Should suggest a directory (scripts or src), not package.json
    expect(frame).not.toContain("package.json");
  });

  it("shows no suggestion for non-matching path", async () => {
    const { lastFrame, stdin } = render(<PathInput onSubmit={() => {}} />);

    // Type path that doesn't match anything
    stdin.write(testDir + "/nonexistent");
    await new Promise((resolve) => setTimeout(resolve, 200));

    const frame = stripAnsi(lastFrame()!);
    // The suggestion should be empty (just the input value, no autocomplete suffix)
    expect(frame).toContain(testDir + "/nonexistent");
    // Should not have any suggestion suffix like ".json" or "/"
    expect(frame).not.toMatch(/nonexistent.+[a-zA-Z]/);

  });

  it("handles non-existent directory gracefully", async () => {
    const { lastFrame, stdin } = render(<PathInput onSubmit={() => {}} />);

    // Type path to non-existent directory
    stdin.write("/this/path/does/not/exist/file");
    await new Promise((resolve) => setTimeout(resolve, 200));

    // Should not crash, just show the input
    expect(stripAnsi(lastFrame()!)).toContain("/this/path/does/not/exist/file");
  });
});
