import preact from '@preact/preset-vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [preact()],
  build: {
    // embedded by spikehog/panel/ui.go
    outDir: '../ui/dist',
    emptyOutDir: true,
    target: 'es2022',
  },
  server: {
    // the panel checks Origin against Host on writes, so the proxy keeps the browser's Host
    proxy: { '/api': { target: 'http://127.0.0.1:8080', changeOrigin: false } },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['src/test/setup.ts'],
    include: ['src/**/*.test.{ts,tsx}'],
    // tokens.test.ts reads the colours; other CSS stays out of the tests
    css: { include: [/tokens\.css/] },
  },
});
