/// <reference types="vitest/config" />
import react from '@vitejs/plugin-react'
import { msw } from 'msw/vite'
import { defineConfig } from 'vite'
import { seo } from './scripts/seo.ts'

// The Go server when mocks are off (VITE_MOCKS=off npm run dev). Same origin in production, so no CORS.
const backend = process.env.HUMAI_BACKEND_URL ?? 'http://localhost:8080'

export default defineConfig({
  plugins: [
    react(),
    // Head tags, static landing text, structured data, terms/privacy pages, robots.txt and sitemap.xml (FE-11).
    seo(),
    // Serves mockServiceWorker.js to the dev server. `apply: 'serve'` keeps it out of `vite build`: in worker-only mode
    // the plugin would otherwise emit the worker into dist/ (scripts/check-dist.mjs fails the build if it does).
    { ...msw({ mode: 'worker-only' }), apply: 'serve' },
  ],
  server: {
    proxy: {
      '/api': { target: backend, changeOrigin: true },
      '/ws': { target: backend.replace(/^http/, 'ws'), ws: true },
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test/setup.ts'],
    include: ['src/**/*.test.{ts,tsx}', 'scripts/**/*.test.ts'],
    restoreMocks: true,
  },
})
