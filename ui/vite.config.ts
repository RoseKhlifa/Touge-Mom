/// <reference types="vitest/config" />
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

const here = (path: string): string => decodeURIComponent(new URL(path, import.meta.url).pathname).replace(/^\/([A-Za-z]:)/, '$1');

// The desktop client's interface. The build carries a manifest
// (.vite/manifest.json), which tells the Go service it is serving a Vite
// build: index.html and the content-hashed files in assets/.
export default defineConfig({
  root: here('.'),
  base: '/',
  plugins: [react()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    manifest: true,
    sourcemap: false,
    // WebView2 (evergreen Chromium) and WKWebView from macOS 13 (Safari 16).
    target: ['chrome111', 'safari16'],
    // The 霞鹜文楷 slices stay files: each is loaded only for the characters
    // a page shows.
    assetsInlineLimit: (file: string) => (file.endsWith('.woff2') ? false : undefined),
  },
  server: {
    port: 5180,
    fs: { allow: [here('..')] },
  },
  test: {
    root: here('.'),
    include: ['src/**/*.test.ts'],
    environment: 'node',
  },
});
