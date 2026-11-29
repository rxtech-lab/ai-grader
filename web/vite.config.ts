import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The Go listener proxies UI and hot-reload traffic to Vite during development.
// API traffic always goes directly to the same canonical Grader origin.
export default defineConfig({
  plugins: [
    react(),
    {
      name: "go-embed-placeholder",
      generateBundle() {
        this.emitFile({ type: "asset", fileName: ".gitkeep", source: "" });
      },
    },
  ],
  envDir: false,
  server: { host: "127.0.0.1", port: 5173, strictPort: true },
  build: { outDir: "dist", emptyOutDir: true, chunkSizeWarningLimit: 1500 },
});
