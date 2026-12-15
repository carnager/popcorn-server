import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
export default defineConfig({
  base: "./",
  build: { outDir: "../caramel-dist", emptyOutDir: true },
  plugins: [react(), tailwindcss()],
  server: { proxy: { "/api": "http://127.0.0.1:8097" } },
});
