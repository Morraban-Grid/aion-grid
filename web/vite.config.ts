import { fileURLToPath, URL } from 'node:url';

import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import type { ProxyOptions } from 'vite';
import { defineConfig } from 'vitest/config';

// The browser sees one origin (ADR-0139). The patterns end at a slash, so that a page such as
// /oauth-clients is never taken for a path of Hydra.
export function proxies(env: NodeJS.ProcessEnv): Record<string, ProxyOptions> {
  const api = env.AION_WEB_API_URL || 'http://127.0.0.1:8080';
  const hydra = env.AION_WEB_HYDRA_URL || 'http://127.0.0.1:4444';
  return {
    '^/api(/|\\?|$)': { target: api },
    '^/oauth2/': { target: hydra },
    '^/\\.well-known/': { target: hydra },
    '^/userinfo(\\?|$)': { target: hydra },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: { port: 5173, strictPort: true, proxy: proxies(process.env) },
  build: { sourcemap: false },
  test: { environment: 'jsdom', setupFiles: ['./src/test/setup.ts'] },
});
