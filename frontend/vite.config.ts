import { fileURLToPath, URL } from "node:url";

import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// ADR-0032: the new build variable wins; the Cairn-era name is still read for
// one release cycle and warns instead of silently falling back to the default.
const proxyTarget = (() => {
  const current = process.env.VITE_COBBLE_PROXY_TARGET;
  const legacy = process.env.VITE_CAIRN_PROXY_TARGET;
  if (!current && legacy) console.warn("VITE_CAIRN_PROXY_TARGET is deprecated; set VITE_COBBLE_PROXY_TARGET instead.");
  return current ?? legacy ?? "http://127.0.0.1:8765";
})();

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      "/api": {
        target: proxyTarget,
        changeOrigin: false,
      },
    },
  },
});
