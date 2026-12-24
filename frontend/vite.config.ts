import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const ui = path.resolve(here, 'ph-ui');
const peers = ['react', 'react-dom', 'lucide-react', '@base-ui/react', 'class-variance-authority', 'clsx', 'tailwind-merge'];
export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: [{ find: '@protohub/ui/styles.css', replacement: path.join(ui, 'styles.css') }, { find: '@protohub/ui', replacement: path.join(ui, 'src/index.ts') }, ...peers.map(name => ({ find: name, replacement: path.resolve(here, 'node_modules', name) }))],
    dedupe: peers,
  },
  server: { port: 4784, fs: { allow: [here, ui] }, proxy: { '/api': { target: 'http://127.0.0.1:4783', changeOrigin: false } } },
  build: { sourcemap: false },
});
