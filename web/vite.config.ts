import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react()],
  build: { assetsDir: '_assets', chunkSizeWarningLimit: 1500 },
  server: { proxy: { '/_api': 'http://127.0.0.1:8080' } },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['tests/setup.ts'],
    include: ['tests/**/*.test.{ts,tsx}'],
    // Primer's modules import CSS, which only Vite can load.
    server: { deps: { inline: [/@primer\/react/] } },
  },
})
