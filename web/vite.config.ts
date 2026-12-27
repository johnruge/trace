import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// During development Vite plays Caddy's part and passes these to the Go server.
const server = "http://127.0.0.1:8081";

export default defineConfig({
  plugins: [react()],
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    proxy: { "/api": server, "/mcp": server, "/openapi.json": server, "/llms.txt": server },
  },
  build: { assetsInlineLimit: 0 },
});
