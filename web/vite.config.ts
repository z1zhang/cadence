import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import path from "node:path";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "src"),
    },
  },
  server: {
    port: 5173,
    proxy: {
      // Dev only: API calls go to the local Go server.
      "/api": "http://localhost:8080",
    },
  },
  build: {
    rollupOptions: {
      output: {
        // Long-lived vendor chunks: the app shell changes often, these
        // libraries do not, and one 600 kB entry chunk delays first paint.
        manualChunks(id: string) {
          if (!id.includes("node_modules")) return undefined;
          // React itself stays in the entry chunk: splitting it created a
          // vendor <-> react chunk cycle, which is worse than a big chunk.
          if (id.includes("react-router")) return "router";
          if (id.includes("@tanstack")) return "query";
          if (id.includes("i18next")) return "i18n";
          if (id.includes("lucide-react")) return "icons";
          if (id.includes("zod") || id.includes("react-hook-form") || id.includes("@hookform")) {
            return "forms";
          }
          // Charts are the heaviest dependency and only the dashboard
          // needs them; keep them in their own lazily-referenced chunk.
          if (id.includes("recharts") || id.includes("d3-") || id.includes("victory")) {
            return "charts";
          }
          if (id.includes("@radix-ui")) return "radix";
          if (id.includes("date-fns") || id.includes("react-day-picker")) return "date";
          return undefined;
        },
      },
    },
  },
});
