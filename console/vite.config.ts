import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// The console contract this build was written against. The api publishes its
// own number on every console response; a mismatch shows a reload banner.
// Unlike the query vocabulary, every change counts: a page built before a
// field existed is a page that drops it without saying so.
const CONTRACT = 21

// The bundle is served under /console by the edge, beside the app at the
// root. Vite has to know, or every asset is asked for at the root and the
// app's index.html comes back instead of the script.
const BASE = '/console/'

const BACKEND = process.env.XDOS_BACKEND ?? 'http://127.0.0.1:18080'
const BACKEND_HOST = process.env.XDOS_BACKEND_HOST ?? new URL(BACKEND).hostname

export default defineConfig({
  base: BASE,
  plugins: [react()],
  define: { __CONSOLE_CONTRACT__: CONTRACT },
  server: {
    proxy: {
      '/api': { target: BACKEND, changeOrigin: false, headers: { host: BACKEND_HOST } },
    },
  },
})
