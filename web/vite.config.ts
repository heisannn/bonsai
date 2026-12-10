import { fileRoutes } from 'filesystem-routing/vite';
import { loadEnv } from 'vite';
import { defineConfig } from 'vitest/config';
import solid from '@solidjs/vite-plugin';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '.', 'BONSAI_');
  const apiTarget = env.BONSAI_API_URL || 'https://api.bonsai-dev.orb.local';
  const osuTarget =
    env.BONSAI_OSU_URL || apiTarget.replace('://api.', '://osu.');
  return {
    // Turnkey client mode: no index.html and no mount file — the plugin generates
    // the entries around src/App.tsx (wrapped in src/Document.tsx) and `vite build`
    // prerenders the shell into a purely static dist/client.
    plugins: [
      // `extensions` makes @solidjs/vite-plugin also compile the `?pick=` route
      // modules the fileRoutes plugin emits (their ids end in a query string).
      solid({ start: true, extensions: ['.jsx', '.tsx'], diagnostics: true }), // add `ssr: true` for streaming SSR
      fileRoutes({ types: true }),
    ],
    server: {
      port: 5173,
      proxy: {
        '/api': { target: apiTarget, changeOrigin: true, secure: false },
        // A plain '/d' prefix would also capture app routes like /dashboard.
        '^/d/': { target: osuTarget, changeOrigin: true, secure: false },
      },
    },
    optimizeDeps: { exclude: ['@ui-sdk/core'] },
    test: {
      environment: 'jsdom',
      globals: false,
      setupFiles: ['./vitest-setup.ts'],
      isolate: false,
    },
    build: {
      target: 'esnext',
      assetsInlineLimit: 0,
    },
  };
});
