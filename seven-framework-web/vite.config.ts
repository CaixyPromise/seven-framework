import path from 'node:path';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

const devApiTarget = process.env.VITE_DEV_API_TARGET?.trim() || 'http://127.0.0.1:9277';

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      '@': path.resolve(__dirname, 'src'),
      config: path.resolve(__dirname, 'config'),
    },
  },
  server: {
    host: '127.0.0.1',
    port: 5177,
    strictPort: true,
    proxy: {
      '/api': {
        target: devApiTarget,
        changeOrigin: true,
        configure(proxy) {
          // Forward an abrupt SSE upstream close instead of leaving fetch half-open.
          proxy.on('proxyRes', (upstream, _request, client) => {
            if (upstream.headers['content-type']?.startsWith('text/event-stream')) {
              upstream.once('aborted', () => client.destroy());
            }
          });
        },
      },
    },
  },
});
