// The application with a stand-in of the session, the browser and the API.
import { createMemoryHistory } from '@tanstack/react-router';
import { render } from '@testing-library/react';
import { vi } from 'vitest';

import { App } from '@/app/app';
import { createAppRouter } from '@/app/router';
import type { Session } from '@/lib/auth/session';

export type Call = { method: string; path: string; body: unknown; token: string | null };
export type Answers = Record<string, () => Response>;

export const me = () => Response.json({ id: '1', email: 'ana@example.com', role: 'viewer' });
export const next = () => Response.json({ redirect_to: 'http://localhost:3000/next' });
export const problem = (status: number, headers?: Record<string, string>) => () =>
  new Response('{}', {
    status,
    headers: { 'content-type': 'application/problem+json', ...headers },
  });

export function openApp(
  path: string,
  { token = 'the-token' as string | null, inFrame = false, answers = {} as Answers } = {},
) {
  const calls: Call[] = [];
  const all: Answers = { 'GET /auth/me': me, ...answers };
  vi.stubGlobal('fetch', async (request: Request) => {
    const url = new URL(request.url);
    const call = {
      method: request.method,
      path: url.pathname.replace('/api/v1', ''),
      body: request.method === 'POST' ? JSON.parse((await request.text()) || 'null') : url.search,
      token: request.headers.get('authorization'),
    };
    calls.push(call);
    const answer = all[`${call.method} ${call.path}`];
    if (!answer) throw new TypeError('unreachable');
    return answer();
  });
  const session = {
    token: () => token,
    subscribe: () => () => {},
    start: vi.fn(async () => {}),
    complete: vi.fn<Session['complete']>(async () => '/queues'),
    logout: vi.fn(),
  };
  const host = { inFrame, go: vi.fn(), tellParent: vi.fn() };
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }));
  render(<App router={router} session={session} host={host} />);
  return { router, session, host, calls };
}
