import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// During development Vite plays Caddy's part and passes /api to the Go server.
export default defineConfig({
  plugins: [react()],
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    proxy: { "/api": "http://127.0.0.1:8081" },
  },
  build: { assetsInlineLimit: 0 },
});
