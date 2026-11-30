import { defineConfig } from 'vite'

// The browser talks to everything through this dev server, so there is no CORS to configure:
//   /relay/* → GOFF relay proxy (flag evaluation, data collector, websocket for live changes)
//   /api/*   → admin API (only used to list the flags that exist)
const relay = process.env.RELAY_URL ?? 'http://localhost:1031'
const admin = process.env.ADMIN_URL ?? 'http://localhost:8080'

export default defineConfig({
  server: {
    port: Number(process.env.VITE_PORT ?? 5180),
    strictPort: true,
    proxy: {
      '/relay': { target: relay, ws: true, changeOrigin: true, rewrite: (p) => p.replace(/^\/relay/, '') },
      '/api': { target: admin, changeOrigin: true },
    },
  },
})
