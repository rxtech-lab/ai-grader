// Compatibility entry point for installations that use `bun run index.ts`.
const grader = Bun.spawnSync(["go", "run", ".", ...Bun.argv.slice(2)], {
  stdin: "inherit",
  stdout: "inherit",
  stderr: "inherit",
});
process.exit(grader.exitCode);
