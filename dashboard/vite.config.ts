import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

// recharts alone is about 500 kB; one chunk is fine for a local static report.
const CHUNK_SIZE_WARNING_KB = 800;

export default defineConfig({
  plugins: [react()],
  base: "./",
  build: { chunkSizeWarningLimit: CHUNK_SIZE_WARNING_KB },
  test: { environment: "node", include: ["src/**/*.test.ts"] },
});
