import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// The public demo site: static files only, with no server behind it.
export default defineConfig({
  root: "demo",
  plugins: [react()],
  server: { host: "127.0.0.1", port: 5199, strictPort: true },
  preview: { host: "127.0.0.1", port: 5199, strictPort: true },
  build: { outDir: "../demo-dist", emptyOutDir: true, assetsInlineLimit: 0 },
});
