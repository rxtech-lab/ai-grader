import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// During development, proxy the API to `go run . --no-open` on port 7420.
// The Origin header is dropped so the Go server's same-origin check passes.
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      "/api": {
        target: "http://127.0.0.1:7420",
        changeOrigin: true,
        configure: (proxy) => proxy.on("proxyReq", (req) => req.removeHeader("origin")),
      },
    },
  },
  build: { outDir: "dist", emptyOutDir: true, chunkSizeWarningLimit: 1500 },
});
