import { fileURLToPath, URL } from 'node:url'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      '@console': fileURLToPath(new URL('./packages/console/src', import.meta.url)),
    },
  },
  test: {
    environment: 'jsdom',
    fsModuleCache: false,
    include: ['apps/**/*.test.{ts,tsx}', 'packages/**/*.test.{ts,tsx}', 'scripts/**/*.test.mjs'],
    setupFiles: ['./scripts/test-setup.ts'],
    clearMocks: true,
    restoreMocks: true,
  },
})
