import { defineConfig } from 'vitest/config'
import react, { reactCompilerPreset } from '@vitejs/plugin-react'
import babel from '@rolldown/plugin-babel'
import tailwindcss from '@tailwindcss/vite'

const manualChunkGroups: Record<string, string[]> = {
  vendor: [
    'react',
    'react-dom',
    'react-router-dom',
  ],
  utils: [
    'clsx',
    'tailwind-merge',
    'class-variance-authority',
  ],
  icons: [
    'lucide-react',
  ],
  terminal: [
    '@xterm/xterm',
    '@xterm/addon-fit',
  ],
}

const resolveManualChunk = (id: string) =>
  Object.entries(manualChunkGroups).find(([, packageNames]) =>
    packageNames.some((packageName) => id.includes(`/node_modules/${packageName}/`)),
  )?.[0]

export default defineConfig({
  plugins: [
    react(),
    babel({ presets: [reactCompilerPreset()] }),
    tailwindcss(),
  ],
  server: {
    host: '127.0.0.1',
    proxy: {
      '/api/v1/ai': {
        target: process.env.AI_AGENT_URL || 'http://127.0.0.1:8091',
        changeOrigin: true,
      },
      '/api': {
        target: process.env.BACKEND_URL || 'http://127.0.0.1:8090',
        changeOrigin: true,
        ws: true,
      },
    },
  },
  resolve: {
    alias: { "@": import.meta.dirname + "/src" },
  },
  test: {
    globals: true,
    environment: 'jsdom',
    setupFiles: './src/test/setup.ts',
    css: true,
    maxWorkers: 2,
  },
  build: {
    target: 'esnext',
    minify: 'esbuild',
    cssCodeSplit: true,
    rollupOptions: {
      output: {
        manualChunks: resolveManualChunk,
      },
    },
  },
});
