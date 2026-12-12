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
        manualChunks: {
          react: ["react", "react-dom"],
          table: ["@tanstack/react-table", "@tanstack/react-virtual"],
          icons: ["lucide-react"],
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
