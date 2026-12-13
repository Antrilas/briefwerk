import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";

// Der Build landet in web/static/app und wird ins Go-Programm eingebettet.
// Im Entwicklungsmodus leitet Vite /api an den Go-Server (Port 8080) weiter.
export default defineConfig({
  plugins: [svelte()],
  base: "./",
  build: {
    outDir: "../static/app",
    emptyOutDir: true,
    assetsInlineLimit: 0,
    reportCompressedSize: false,
  },
  server: {
    proxy: { "/api": "http://127.0.0.1:8080" },
  },
});
