import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    globals: true,
    environment: "node",
    include: ["**/*.{test,spec}.{js,mjs,cjs,ts,mts,cts,jsx,tsx}"],
    exclude: ["node_modules", "dist", "src/contracts/**"],
    watch: false,
    maxConcurrency: 1,
    maxWorkers: 1,
    testTimeout: 30000, // 30 seconds for E2E tests with grading flows
  },
});
