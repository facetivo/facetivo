import react from '@vitejs/plugin-react'
import { fileURLToPath, URL } from 'node:url'
import { defineConfig, type Plugin } from 'vite'

// KaTeX ships every face three times — woff2, woff, ttf — and its stylesheet lists all three
// in each `@font-face`. Every one of them is a file the build copies and the browser never
// asks for: any browser that can render the workbench supports woff2, and a `src` list is
// tried in order, so the older formats are dead weight (~880 kB of it).
//
// Dropping them from the stylesheet before Vite resolves the URLs also stops Vite from
// emitting the files, which is why this is a `transform` and not a post-build delete.
function katexWoff2Only(): Plugin {
  return {
    name: 'facetivo:katex-woff2-only',
    enforce: 'pre',
    transform(code, id) {
      if (!id.includes('katex') || !id.endsWith('.css')) return null
      const trimmed = code.replace(
        /,\s*url\([^)]*?\.(?:woff|ttf)\)\s*format\(\s*['"](?:woff|truetype)['"]\s*\)/g,
        '',
      )
      return trimmed === code ? null : { code: trimmed, map: null }
    },
  }
}

export default defineConfig({
  plugins: [react(), katexWoff2Only()],
  resolve: {
    alias: {
      '@console': fileURLToPath(new URL('../../packages/console/src', import.meta.url)),
    },
  },
  server: {
    port: 5174,
    proxy: {
      '/api': {
        target: process.env.VITE_PROXY_TARGET ?? 'http://localhost:8080',
        changeOrigin: false,
      },
      '^/\\.well-known/oauth-(protected-resource|authorization-server)/api/workbench/mcp(?:/oauth)?(?:$|\\?)': {
        target: process.env.VITE_PROXY_TARGET ?? 'http://localhost:8080',
        changeOrigin: false,
      },
    },
  },
})
