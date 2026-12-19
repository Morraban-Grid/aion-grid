// @vitest-environment node
import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { createServer as createVite, type ViteDevServer } from 'vite';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { proxies } from '../vite.config';

function standIn(name: string): Promise<Server> {
  const server = createServer((request, response) => response.end(`${name} ${request.url}`));
  return new Promise((resolve) => server.listen(0, '127.0.0.1', () => resolve(server)));
}

const address = (server: { address(): unknown }) =>
  `http://127.0.0.1:${(server.address() as AddressInfo).port}`;

describe('AC-042-07 the proxy of the development server', () => {
  let api: Server, hydra: Server, vite: ViteDevServer;

  beforeAll(async () => {
    [api, hydra] = await Promise.all([standIn('api'), standIn('hydra')]);
    vite = await createVite({
      configFile: false,
      logLevel: 'silent',
      server: {
        host: '127.0.0.1',
        port: 0,
        proxy: proxies({ AION_WEB_API_URL: address(api), AION_WEB_HYDRA_URL: address(hydra) }),
      },
    });
    await vite.listen();
  });

  afterAll(async () => {
    await vite.close();
    api.close();
    hydra.close();
  });

  const get = async (path: string) =>
    (await fetch(address(vite.httpServer as Server) + path)).text();

  it.each([
    ['/api/v1/tasks?limit=1', 'api'],
    ['/oauth2/auth?client_id=x', 'hydra'],
    ['/.well-known/openid-configuration', 'hydra'],
    ['/userinfo', 'hydra'],
  ])('sends %s to %s', async (path, name) => {
    expect(await get(path)).toBe(`${name} ${path}`);
  });

  it.each(['/oauth-clients', '/apis', '/auth/login'])('keeps %s', async (path) => {
    expect(await get(path)).not.toMatch(/^(api|hydra) /);
  });
});
