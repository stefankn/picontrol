import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import { mockBackend } from './mock/plugin.ts';

// The built UI is embedded in the Go binary (D4). During `npm run dev`, a
// mock backend answers /api, since the development Mac can't reach the Pi.
export default defineConfig(({ command }) => ({
  base: './',
  plugins: [svelte(), tailwindcss(), command === 'serve' && mockBackend()],
  build: {
    outDir: 'dist',
    // npm run build puts dist/.gitkeep back: it is committed, so the Go
    // embed works without a UI build.
    emptyOutDir: true,
    // The UI, and the API docs (Swagger UI, D15) as a page of their own.
    rollupOptions: {
      input: { index: 'index.html', 'api-docs': 'api-docs.html' },
    },
    // Swagger UI is one 1.6 MB bundle, loaded only by the docs page.
    chunkSizeWarningLimit: 2000,
  },
}));
