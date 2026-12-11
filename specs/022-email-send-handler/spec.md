# 022 — Handler `email.send`
Status: In progress
Phase: 2 · Requirements: FR-010, FR-017, FR-021 · ADRs: ADR-0068, ADR-0104, ADR-0105

## Context and goal

`email.send` is one of the task types of version 1: it sends an email. In local development the mail
server is Mailpit, so no message leaves the machine. This feature declares the type and adds its
handler to `aion worker`.

## Scope

In scope:

- The type `email.send` in the registry: runtime `go`, priority `default`, timeout 30 s by default
  and 5 min at most, the default retries of the system.
- Its handler: one message per task over SMTP, with a text body and an optional HTML version.
- The settings of the mail server and the sender.

Out of scope:

- Attachments, copies, templates and a sender chosen by the client.
- Authentication, TLS and real mail providers.
- Avoiding repeated messages after a crash (ADR-0105).

## User stories

- As a client, I want to send an email without waiting for the mail server, so that my request
  returns at once and a failure is retried.

## Acceptance criteria

- AC-022-01 — Given a client, when it lists the task types, then `email.send` is there with its schema, runtime, priority, timeouts and retries.
- AC-022-02 — Given a payload without `to`, `subject` or `text`, with no recipient or more than 10, with an address that is not valid, with a line break in the subject or an address, with a subject over 200 characters or with an unknown field, when it is submitted, then it is refused and no task is created.
- AC-022-03 — Given a valid task with `text`, when it runs, then the mail server receives one message from the configured sender to every recipient with that subject and body, and the task is `succeeded` with the result `{"message_id": "<...>", "recipients": n}`.
- AC-022-04 — Given `html` too, then the message has both versions.
- AC-022-05 — Given subject and bodies with non-ASCII text and long lines, then they arrive unchanged.
- AC-022-06 — Given the mail server cannot be reached, answers 4xx or does not answer in time, then the attempt is a retryable failure.
- AC-022-07 — Given the mail server answers 5xx, for example to a recipient, then the task is `failed` without retries and no message is sent.
- AC-022-08 — Given two attempts of one task, then both messages have the same `Message-ID`.
- AC-022-09 — Given the role `worker`, then `AION_SMTP_ADDR` (`127.0.0.1:1025`) and `AION_SMTP_FROM` (`aion@aion.localhost`) are used, and a wrong value stops the start naming the variable.
- AC-022-10 — Given any outcome, then no address, subject or body appears in the logs or in `last_error`.

## Edge cases and errors

- A payload that reaches the handler and is not valid is a permanent error.
- The context of the attempt ends the connection with the server.

## Non-functional notes

- A text that looks like an end of message (a line with only a dot) arrives as written.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-022-01 | FR-010 | `TestAC_022_01_Declaration`, `TestAC_022_EmailFromTheAPIToTheMailbox` |
| AC-022-02 | FR-010 | `TestAC_022_02_Payload`, `TestAC_022_EmailFromTheAPIToTheMailbox` |
| AC-022-03 | FR-017 | `TestAC_022_03_04_05_08_Mailpit`, `TestAC_022_EmailFromTheAPIToTheMailbox`, `TestSendsToEveryRecipient`, `TestEmailSendsOneMessage` |
| AC-022-04 | FR-017 | `TestAC_022_03_04_05_08_Mailpit`, `TestEmailSendsOneMessage` |
| AC-022-05 | FR-017 | `TestAC_022_03_04_05_08_Mailpit` |
| AC-022-06 | FR-017 | `TestAC_022_06_RetryableFailures`, `TestEmailFailures` |
| AC-022-07 | FR-021 | `TestAC_022_07_PermanentFailures`, `TestEmailFailures` |
| AC-022-08 | FR-017 | `TestAC_022_03_04_05_08_Mailpit`, `TestEmailSendsOneMessage` |
| AC-022-09 | FR-017 | `TestAC_022_09_Mail`, `TestAC_022_09_WorkerRefusesWrongMailSettings` |
| AC-022-10 | FR-017 | `TestAC_022_EmailFromTheAPIToTheMailbox`, `TestAC_022_06_RetryableFailures`, `TestAC_022_07_PermanentFailures`, `TestEmailFailures` |

## Open questions
- None.
