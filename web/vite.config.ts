import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// The dev server proxies the API to the admin service (docker compose or `go run`).
const api = process.env.API_URL ?? 'http://localhost:8080'

export default defineConfig({
  plugins: [react()],
  server: {
    port: Number(process.env.VITE_PORT ?? 5173),
    proxy: { '/api': api, '/healthz': api },
  },
  build: {
    outDir: '../internal/webui/dist',
    emptyOutDir: true,
  },
})
