# ADR-0105 — `email.send` sends text and HTML through plain SMTP, and may repeat
Status: Accepted
Date: 2026-12-11
## Context
The design names the `email.send` task and Mailpit (ADR-0068), not its payload, the connection or
what happens when an attempt is repeated.
## Decision
- The payload has 1 to 10 recipients, a subject, a text body and an optional HTML version. There are
  no attachments, copies or templates. The sender is a setting, never chosen by the client.
- The connection is SMTP without authentication or TLS, which is what Mailpit takes. A real mail
  provider needs a later decision.
- Delivery is at least once (ADR-0012): an attempt that is repeated can send the message again. Every
  attempt of a task uses the same `Message-ID`.
- A reply 5xx of the server is a permanent error; any other failure is retried.
## Alternatives considered
Text only; attachments from SeaweedFS; recording sent messages to avoid repeats.
## Consequences
Version 1 cannot send email through a provider that requires a login.
