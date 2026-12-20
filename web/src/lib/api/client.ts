import createClient from 'openapi-fetch';

import type { Session } from '@/lib/auth/session';

import type { paths } from './schema';

export type Api = ReturnType<typeof createApi>;

// The API is on the same origin (ADR-0139). Every request carries the token of the person, and a
// token that the API refuses starts the login again.
export function createApi(session: Session) {
  const api = createClient<paths>({
    baseUrl: `${window.location.origin}/api/v1`,
    fetch: (request) => window.fetch(request),
  });
  api.use({
    onRequest({ request }) {
      const token = session.token();
      if (token) request.headers.set('Authorization', `Bearer ${token}`);
      return request;
    },
    onResponse({ request, response }) {
      if (response.status === 401 && request.headers.has('Authorization')) {
        void session.start(window.location.pathname);
      }
    },
  });
  return api;
}
