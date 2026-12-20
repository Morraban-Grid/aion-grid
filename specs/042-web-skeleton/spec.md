# 042 — Web skeleton of the dashboard
Status: Done
Phase: 5 · Requirements: FR-042, NFR-007 · ADRs: ADR-0139

## Context and goal

The API of the dashboard exists (specs 040 and 041). This feature creates the web application on which the screens are
built: its tools, its layout, the typed client of the API, the single origin and the nginx image.

## Scope

In scope:

- `web/`: Vite, React, TypeScript in strict mode, pnpm, Tailwind, shadcn/ui, TanStack Query and TanStack Router.
- The TypeScript client generated from `api/openapi.yaml`.
- A layout with the navigation of the screens of FR-042, a placeholder in each, a page for unknown addresses and the
  light and dark themes.
- The proxy of the development server, the nginx image with security headers, the issuer of Hydra.
- `make` targets, CI jobs and documentation.

Out of scope:

- Login, consent, tokens and the guard of the pages (043). The content of every screen (044 to 050). Charts.
- Kubernetes (055 and after).

## User stories

- As a developer, I want `make dev-web` to give me the dashboard talking to the local API and Hydra.
- As a person who uses the dashboard, I want to move between its sections and read it in light or dark.
- As a security reviewer, I want strict security headers and no other origin involved.

## Acceptance criteria

- AC-042-01 — Given the repository, then `web/` pins exact versions of its dependencies and of pnpm, with a lock file,
  and all of them are free and open source.
- AC-042-02 — Given `make generate`, then the types of the client come from `api/openapi.yaml`, and
  `make check-generate` fails when they are out of date.
- AC-042-03 — Given `make lint` and `make test`, then eslint, prettier, the strict type check and the tests of the web
  run with them, and CI runs them on every pull request.
- AC-042-04 — Given the dashboard, then it has a navigation to Overview, Tasks, Queues, Workers, DLQ, Cron schedules,
  Users and OAuth2 clients; each address shows its placeholder, also when opened directly, and an unknown one says so.
- AC-042-05 — Given no choice of the person, then the theme follows the system; given a choice with the button, then it
  is applied at once and kept after a reload.
- AC-042-06 — Given a keyboard or a narrow screen, then the navigation and the theme button can be used, and have
  accessible names.
- AC-042-07 — Given the development server, then `/api`, `/oauth2`, `/.well-known` and `/userinfo` reach the API and
  Hydra.
- AC-042-08 — Given `make images`, then `aion-grid/web:dev` serves the application as a user that is not root, forwards
  the same paths to the addresses given by its environment, and answers its health check.
- AC-042-09 — Given an answer of the image, then it has a Content-Security-Policy that only allows its own origin and
  no framing by other origins (ADR-0141), `X-Content-Type-Options` and `Referrer-Policy`; files with a hash are cached and the page is not.
- AC-042-10 — Given `make dev-deps`, then the issuer of Hydra is `http://localhost:5173`, the API accepts its tokens
  and reads its keys from Hydra, and the flow of spec 041 still works.
- AC-042-11 — Given the README, `docs/ARCHITECTURE.md` and `.env.example`, then they describe how to run, build and
  configure the dashboard.

## Edge cases and errors

- An address under `/api` or `/oauth2` never gets the page of the application: it gets the answer of the service, or an
  error of the proxy when the service is down.
- When the storage of the browser cannot be used, the theme button still works for the visit.

## Non-functional notes

- No script, style or font is loaded from another host.
- The text of the dashboard is in English.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-042-01 | FR-042 | `test_ac_042_01_exact_versions_and_lock`, `test_ac_042_01_free_licences` |
| AC-042-02 | FR-042 | `test_ac_042_02_the_client_is_generated_and_checked`, `make check-generate` |
| AC-042-03 | FR-042 | `test_ac_042_03_make_and_ci_run_the_web` |
| AC-042-04 | FR-042 | `app.test.tsx`: AC-042-04 navigation |
| AC-042-05 | FR-042 | `app.test.tsx`: AC-042-05 themes |
| AC-042-06 | FR-042 | `app.test.tsx`: AC-042-06 keyboard and narrow screens |
| AC-042-07 | FR-042 | `proxy.test.ts`: AC-042-07 |
| AC-042-08 | FR-042 | `test_ac_042_08_serves_the_application_without_root`, `test_ac_042_08_forwards_to_the_services`, `test_ac_042_08_needs_both_addresses` |
| AC-042-09 | NFR-007 | `test_ac_042_09_ac_043_10_headers_and_caching`, `test_ac_042_09_the_log_has_no_query` |
| AC-042-10 | NFR-007 | `TestLoadAuthDefaults`, `TestAC_041_13_TheWholeFlow`, `test_ac_005_04_hydra_jwt` |
| AC-042-11 | FR-042 | `test_ac_042_11_the_documents_describe_the_dashboard` |

## Open questions
- None.
