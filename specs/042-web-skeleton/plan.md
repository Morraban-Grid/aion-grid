# 042 — Plan

## Modules and layers touched

- `web/` (new): `src/app` (providers, router, layout), `src/components/ui` (shadcn/ui, copied into the repository),
  `src/lib` (API client, theme), `src/routes` (one placeholder per screen), tests beside the files.
- `web/nginx/`: the server template. `deploy/docker/web.Dockerfile`: build with Node, serve with nginx without root.
- `deploy/hydra/hydra.yml` (issuer), `internal/shared/config` (defaults of the issuer and of the keys URL), tests that
  name the old issuer.
- `Makefile` (`web-env`, `dev-web`, `lint-web`, `test-web`; `lint`, `test`, `generate`, `check-generate`, `images`),
  `.github/workflows/ci.yml` (jobs `lint-web` and `test-web`), documentation.

## Domain changes (entities, states, errors)

None.

## Ports (new/changed interfaces)

None.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- Proxy, in Vite and in nginx: `/api` to `AION_WEB_API_URL` (default `http://127.0.0.1:8080`); `/oauth2`,
  `/.well-known` and `/userinfo` to `AION_WEB_HYDRA_URL` (default `http://127.0.0.1:4444`). The image has no
  default: it needs both. `/api/v1/events` is not buffered.
- Image: port 8080, `GET /healthz`.
- Headers: `Content-Security-Policy` (`default-src 'self'`, `frame-ancestors 'none'`, `base-uri 'none'`,
  `form-action 'self'`), `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`. The theme is applied by a
  script file of the application, not inline.

## Data changes (migrations)

None.

## Error handling and idempotency

A page that fails shows an error boundary of the router; an unknown address shows "not found".

## Observability (logs, metrics, spans)

The access log of nginx, without the query of the addresses (it carries challenges and codes).

## Test strategy

| AC | Tests |
|---|---|
| 01, 03, 11 | `tests/repo/test_web.py` |
| 02 | `make check-generate`; `tests/repo/test_web.py` |
| 04 to 06 | Vitest and Testing Library in `web/` |
| 07 | Vitest: the Vite server with stand-in services |
| 08, 09 | `tests/web/test_image.py`: builds and runs the image with a stand-in service (run by `test-web` in CI) |
| 10 | tests of `config`, `TestAC_041_13_TheWholeFlow`, `tests/deps` |

## New dependencies (pinned versions and license)

Runtime: `react` and `react-dom` 19.3.1, `@tanstack/react-router` 1.171.0, `@tanstack/react-query` 5.108.7,
`openapi-fetch` 0.17.0, `@radix-ui/react-slot` 1.5.4, `clsx` 2.1.1, `tailwind-merge` 3.7.3 (MIT);
`class-variance-authority` 0.7.1 (Apache-2.0); `lucide-react` 1.94.0 (ISC).

Development: `vite` 8.4.4, `@vitejs/plugin-react` 6.3.1, `tailwindcss` and `@tailwindcss/vite` 4.3.5,
`openapi-typescript` 7.13.0, `vitest` 5.1.2, `jsdom` 31.3.0, `@testing-library/react` 16.3.3,
`@testing-library/dom` 10.4.2, `@testing-library/jest-dom` 8.0.0, `eslint` 10.17.0, `@eslint/js` 10.0.1,
`typescript-eslint` 8.76.0, `eslint-plugin-react-hooks` 7.1.1, `eslint-config-prettier` 10.2.0, `globals` 17.15.0,
`prettier` 3.10.3, `@types/react` 19.3.4, `@types/react-dom` 19.3.0, `@types/node` 24.19.5 (MIT);
`typescript` 6.0.3 (Apache-2.0).

Tools and images: `pnpm` 12.30.1 (MIT) installed in `bin/`; `node:24.24.0-alpine`;
`nginxinc/nginx-unprivileged:1.30.6-alpine`.

## Risks

- TypeScript 7 is out, but `typescript-eslint` does not support it yet: 6.0.3.
- `openapi-typescript` declares TypeScript 5: the peer rule allows 6, and `make check-generate` shows whether it works.
- The new CI jobs are not required by the branch protection until the owner adds them.
