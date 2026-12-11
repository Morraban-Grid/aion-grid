# 022 — Plan

## Modules and layers touched

`tasks/domain` (the declaration of `email.send`), `tasks/module.go` (the registry), `execution`
(domain, ports, app: `Email`; a new adapter `adapters/smtp`; `module.go`), `internal/shared/config`,
`cmd/aion` (the handlers of the worker), `.env.example` and `README.md`.

## Domain changes (entities, states, errors)

- `tasks/domain.EmailSend()`: runtime `go`, priority `default`, timeout 30 s, at most 5 min, the
  default retries of the settings, and the JSON Schema of the payload: `to` (1 to 10 addresses of
  ASCII letters, up to 254 characters), `subject` (1 to 200 characters without line breaks), `text`
  (not empty) and `html` (optional); no other field.
- `execution/domain.Message{ID, To, Subject, Text, HTML}`. The sender belongs to the mailer.

## Ports (new/changed interfaces)

- `execution/ports.Mailer`: `Send(ctx, Message) error`. A refusal of the server for good is a
  `Permanent` error.

## Application

`execution/app.Email{Mailer}`: reads the payload and checks it again (a wrong one is a permanent
error), sends one message with `Message-ID` `<task_id@aion>` and returns
`{"message_id": ..., "recipients": n}`.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

`execution/adapters/smtp`, with the standard library (`net/smtp`, `mime`):

- one connection per message, closed when the context ends;
- `multipart/alternative` when there is `html`; bodies in quoted-printable and the subject encoded,
  so that non-ASCII text and long lines arrive unchanged;
- an error of the server with code 5xx is permanent; anything else is retried. The text of the error
  keeps only the code, because the answer of a server may repeat an address.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None: `GET /api/v1/task-types` and the submission already work from the registry.

## Configuration

`config.LoadMail`: `AION_SMTP_ADDR` (`127.0.0.1:1025`, host and port) and `AION_SMTP_FROM`
(`aion@aion.localhost`). Only the role `worker` reads them.

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

The logs of the runner are enough; the handler and the adapter log nothing.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01, 02 | unit tests of the declaration with the real schema validator, and an API test |
| 03, 04, 05, 08 | integration tests with Mailpit (`axllent/mailpit:v1.34.1`, as in `make dev-deps`), reading its API |
| 06, 07, 10 | unit tests of the adapter against a small fake SMTP server, and of the handler |
| 09 | unit tests of `LoadMail` and a start test of the role |
| 03, 09 | integration test: submit through the API, run `scheduler` and `worker`, find the message in Mailpit |

## Risks and rollback

- `net/smtp` of the standard library is frozen; it is enough for SMTP without login. A real provider
  would need a later decision.
- Rollback is reverting the pull request; `email.send` tasks already stored would wait in their queue.
