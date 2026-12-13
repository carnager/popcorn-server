import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

export default defineConfig({
  base: "/studio/",
  plugins: [react(), tailwindcss()],
  build: {
    outDir: "../studio-dist",
    emptyOutDir: true,
    sourcemap: false,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (id.includes("/node_modules/react/") || id.includes("/node_modules/react-dom/") || id.includes("/node_modules/scheduler/")) {
            return "react";
          }
          if (id.includes("/node_modules/@tanstack/")) {
            return "table";
          }
          if (id.includes("/node_modules/lucide-react/")) {
            return "icons";
          }
        },
      },
    },
  },
  server: {
    port: 5174,
    proxy: {
      "/api": "http://127.0.0.1:8097",
      "/fonts": "http://127.0.0.1:8097",
    },
  },
});
