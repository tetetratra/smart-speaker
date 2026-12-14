import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'path'
import { randomUUID } from 'node:crypto'

export default defineConfig(({ command }) => {
  // Vite が生成する画面と、その画面を配信するサーバーで同じ ID を使う。
  const version = command === 'build' ? randomUUID() : ''
  return {
    root: path.resolve(__dirname),
    define: { __FRONTEND_VERSION__: JSON.stringify(version) },
    plugins: [react(), {
      name: 'frontend-version',
      generateBundle() {
        this.emitFile({ type: 'asset', fileName: 'build-info.json', source: JSON.stringify({ version }) })
      },
    }],
    server: {
      port: 5173,
      strictPort: true,
    },
    build: {
      outDir: 'dist',
      emptyOutDir: true,
    },
  }
})
