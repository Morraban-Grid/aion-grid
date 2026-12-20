import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { openApp, problem, type Answers } from '@/test/app';
import { systemPrefers } from '@/test/system';

const as = (role: string) => () => Response.json({ id: '1', email: 'ana@example.com', role });
const admin = { 'GET /auth/me': as('admin') };

const summary = (id: string, status = 'queued') => ({
  id,
  type: 'chaos.run',
  status,
  priority: 'default',
  attempt_count: 1,
  last_error: null,
  process_at: null,
  created_at: '2026-12-20T10:00:00Z',
  updated_at: '2026-12-20T10:00:00Z',
  finished_at: null,
});
const task = (status = 'running', extra: object = {}) => ({
  ...summary('t1', status),
  payload: { note: '<img src=x onerror=alert(1)>' },
  timeout_seconds: 60,
  max_retries: 3,
  result: null,
  result_refs: null,
  client_id: 'c',
  trace_id: null,
  ...extra,
});
const page =
  (items: object[], next: string | null = null) =>
  () =>
    Response.json({ items, next_cursor: next });
const json = (body: object) => () => Response.json(body);
const types = page([
  {
    name: 'chaos.run',
    runtime: 'go',
    schema: { title: 'chaos-schema' },
    default_priority: 'default',
    default_timeout_seconds: 60,
    max_timeout_seconds: 3600,
    default_max_retries: 3,
  },
]);
const attempt = (number: number, outcome: string | null, error: string | null) => ({
  id: `e${number}`,
  attempt_number: number,
  worker_id: `worker-${number}`,
  started_at: '2026-12-20T10:00:00Z',
  finished_at: outcome ? '2026-12-20T10:00:02Z' : null,
  outcome,
  error,
});
const queue = (name: string, paused = false) => ({
  name,
  runtime: 'go',
  priority: 'default',
  weight: 3,
  paused,
  depth: { pending: 4, active: 2, scheduled: 1, retry: 0, archived: 5 },
  processed_today: 12,
  failed_today: 3,
  latency_seconds: 1.25,
});

const detail = (status: string, extra: object = {}): Answers => ({
  'GET /tasks/t1': json(task(status, extra)),
  'GET /tasks/t1/executions': page([
    attempt(1, 'retryable_error', 'connection refused'),
    attempt(2, null, null),
  ]),
});

beforeEach(() => {
  systemPrefers(false);
  window.scrollTo = () => {};
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('AC-045-01 the list of tasks', () => {
  it('lists type, status, priority, attempts and time with a link', async () => {
    openApp('/tasks', { answers: { 'GET /tasks': page([summary('t1'), summary('t2', 'dead')]) } });
    const table = await screen.findByRole('table', { name: 'Tasks' });
    const rows = within(table).getAllByRole('row');
    expect(rows).toHaveLength(3);
    for (const text of ['chaos.run', 'queued', 'default', '1']) {
      expect(rows[1]).toHaveTextContent(text);
    }
    expect(within(rows[2] as HTMLElement).getByRole('link', { name: 't2' })).toHaveAttribute(
      'href',
      '/tasks/t2',
    );
  });

  it('says when there is none', async () => {
    openApp('/tasks', { answers: { 'GET /tasks': page([]) } });
    expect(await screen.findByText('There are no tasks.')).toBeInTheDocument();
  });
});

describe('AC-045-02 filters and pages', () => {
  it('keeps the filters in the address and asks the API with them', async () => {
    const app = openApp('/tasks?status=dead', {
      answers: { 'GET /tasks': page([summary('t1', 'dead')]), 'GET /task-types': types },
    });
    expect(await screen.findByLabelText('Status')).toHaveValue('dead');
    fireEvent.change(screen.getByLabelText('Priority'), { target: { value: 'high' } });
    await waitFor(() =>
      expect(app.router.history.location.search).toBe('?status=dead&priority=high'),
    );
    await waitFor(() => expect(app.calls.at(-1)?.body).toBe('?status=dead&priority=high'));
  });

  it('loads the next page while there is one', async () => {
    let asked = 0;
    const app = openApp('/tasks', {
      answers: {
        'GET /tasks': () =>
          asked++ ? page([summary('t2')])() : page([summary('t1')], 'next-cursor')(),
      },
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Load more' }));
    expect(await screen.findByRole('link', { name: 't2' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 't1' })).toBeInTheDocument();
    expect(app.calls.at(-1)?.body).toBe('?cursor=next-cursor');
    expect(screen.queryByRole('button', { name: 'Load more' })).not.toBeInTheDocument();
  });
});

describe('AC-045-03 the detail of a task', () => {
  it('shows data, error and every attempt, as text', async () => {
    openApp('/tasks/t1', { answers: detail('retrying', { last_error: 'the last one' }) });
    const table = await screen.findByRole('table', { name: 'Attempts' });
    const rows = within(table).getAllByRole('row');
    expect(rows[1]).toHaveTextContent('worker-1');
    expect(rows[1]).toHaveTextContent('retryable_error');
    expect(rows[1]).toHaveTextContent('connection refused');
    expect(rows[2]).toHaveTextContent('running');
    expect(screen.getByText('the last one')).toBeInTheDocument();
    expect(screen.getByText(/<img src=x/)).toBeInTheDocument();
    expect(document.querySelector('img')).toBeNull();
  });

  it.each([404, 422])('says that the task does not exist after a %i', async (status) => {
    openApp('/tasks/t1', {
      answers: { 'GET /tasks/t1': problem(status), 'GET /tasks/t1/executions': problem(status) },
    });
    expect(await screen.findByText('The task does not exist.')).toBeInTheDocument();
  });
});

async function openForm(answers: Answers) {
  const app = openApp('/tasks', {
    answers: { ...admin, 'GET /tasks': page([]), 'GET /task-types': types, ...answers },
  });
  fireEvent.click(await screen.findByRole('button', { name: 'New task' }));
  const form = await screen.findByRole('form', { name: 'New task' });
  await within(form).findByRole('option', { name: 'chaos.run' });
  return app;
}
const write = (text: string) =>
  fireEvent.change(screen.getByLabelText('Payload (JSON)'), { target: { value: text } });
const submit = () => fireEvent.click(screen.getByRole('button', { name: 'Submit' }));

describe('AC-045-05 submitting a task', () => {
  it('shows the schema, offers an example and opens the task', async () => {
    const app = await openForm({
      'POST /tasks': () => Response.json({ id: 't1', status: 'queued' }, { status: 202 }),
      ...detail('queued'),
    });
    expect(screen.getByText(/chaos-schema/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Use an example' }));
    expect(screen.getByLabelText('Payload (JSON)')).toHaveValue('{\n  "sleep_ms": 2000\n}');
    fireEvent.change(screen.getByLabelText('Priority of the task'), { target: { value: 'high' } });
    submit();
    await waitFor(() => expect(app.router.state.location.pathname).toBe('/tasks/t1'));
    expect(app.calls.find((c) => c.method === 'POST')?.body).toEqual({
      type: 'chaos.run',
      priority: 'high',
      payload: { sleep_ms: 2000 },
    });
  });

  it.each(['not json', '[1]', 'null'])('refuses %s without asking the API', async (text) => {
    const app = await openForm({});
    write(text);
    submit();
    expect(await screen.findByRole('alert')).toHaveTextContent('must be a JSON object');
    expect(app.calls.filter((c) => c.method === 'POST')).toEqual([]);
    expect(screen.getByLabelText('Payload (JSON)')).toHaveValue(text);
  });

  it('says why the API refused and keeps what was written', async () => {
    await openForm({
      'POST /tasks': () =>
        Response.json(
          { detail: 'The payload is not valid.', errors: [{ field: 'sleep_ms', message: 'low' }] },
          { status: 422, headers: { 'content-type': 'application/problem+json' } },
        ),
    });
    write('{"sleep_ms": -1}');
    submit();
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('The payload is not valid.');
    expect(alert).toHaveTextContent('sleep_ms: low');
    expect(screen.getByLabelText('Payload (JSON)')).toHaveValue('{"sleep_ms": -1}');
  });

  it('sends the same key for the same task', async () => {
    const keys: (string | null)[] = [];
    await openForm({ 'POST /tasks': problem(503) });
    const fetch = window.fetch;
    vi.stubGlobal('fetch', (request: Request) => {
      if (request.method === 'POST') keys.push(request.headers.get('idempotency-key'));
      return fetch(request);
    });
    for (const [text, times] of [
      ['{}', 1],
      ['{}', 2],
      ['{"panic": true}', 3],
    ] as const) {
      write(text);
      submit();
      await waitFor(() => expect(keys).toHaveLength(times));
      await waitFor(() => expect(screen.getByRole('button', { name: 'Submit' })).toBeEnabled());
    }
    expect(keys[0]).toBeTruthy();
    expect(keys[1]).toBe(keys[0]);
    expect(keys[2]).not.toBe(keys[0]);
  });
});

describe('AC-045-06 cancelling', () => {
  it('cancels after a confirmation', async () => {
    const app = openApp('/tasks/t1', {
      answers: {
        ...admin,
        ...detail('running'),
        'POST /tasks/t1/cancel': json(task('running')),
      },
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel task' }));
    expect(app.calls.filter((c) => c.method === 'POST')).toEqual([]);
    fireEvent.click(screen.getByRole('button', { name: 'Yes, cancel it' }));
    expect(await screen.findByRole('status')).toHaveTextContent('Cancellation requested.');
  });

  it('shows why the API refused', async () => {
    openApp('/tasks/t1', {
      answers: {
        ...admin,
        ...detail('queued'),
        'POST /tasks/t1/cancel': () =>
          Response.json(
            { detail: 'The task has ended.' },
            { status: 409, headers: { 'content-type': 'application/problem+json' } },
          ),
      },
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel task' }));
    fireEvent.click(screen.getByRole('button', { name: 'Yes, cancel it' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('The task has ended.');
  });

  it.each(['succeeded', 'failed', 'dead', 'cancelled'])(
    'is not offered when %s',
    async (status) => {
      openApp('/tasks/t1', { answers: { ...admin, ...detail(status) } });
      await screen.findByRole('table', { name: 'Attempts' });
      await screen.findByText('admin');
      expect(screen.queryByRole('button', { name: 'Cancel task' })).not.toBeInTheDocument();
    },
  );
});

describe('AC-045-07 the queues', () => {
  it('shows the numbers of each queue', async () => {
    openApp('/queues', {
      answers: { 'GET /queues': json({ items: [queue('go:default', true)] }) },
    });
    const table = await screen.findByRole('table', { name: 'Queues' });
    const row = within(table).getAllByRole('row')[1] as HTMLElement;
    const cells = within(row)
      .getAllByRole('cell')
      .map((cell) => cell.textContent);
    expect(cells).toEqual(['paused', 'go', 'default', '4', '2', '1', '0', '5', '12', '3', '1.3 s']);
    expect(within(row).getByRole('rowheader')).toHaveTextContent('go:default');
  });
});

describe('AC-045-08 pause and resume', () => {
  it.each([
    [false, 'Pause', 'pause'],
    [true, 'Resume', 'resume'],
  ])('acts on a queue that is paused=%s', async (paused, label, action) => {
    const app = openApp('/queues', {
      answers: {
        ...admin,
        'GET /queues': json({ items: [queue('go:default', paused)] }),
        [`POST /queues/go%3Adefault/${action}`]: json(queue('go:default', !paused)),
      },
    });
    fireEvent.click(await screen.findByRole('button', { name: `${label} go:default` }));
    await waitFor(() => expect(app.calls.some((c) => c.method === 'POST')).toBe(true));
    await waitFor(() =>
      expect(app.calls.filter((c) => c.path === '/queues').length).toBeGreaterThan(1),
    );
  });
});

describe('AC-045-09 a viewer', () => {
  it('is offered nothing to change', async () => {
    const answers = { 'GET /tasks': page([]), 'GET /queues': json({ items: [queue('a')] }) };
    openApp('/tasks', { answers });
    await screen.findByText('viewer');
    await screen.findByText('There are no tasks.');
    expect(screen.queryByRole('button', { name: 'New task' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('link', { name: 'Queues' }));
    await screen.findByRole('table', { name: 'Queues' });
    expect(screen.queryByRole('button', { name: /pause|resume/i })).not.toBeInTheDocument();
  });

  it('cannot cancel', async () => {
    openApp('/tasks/t1', { answers: detail('running') });
    await screen.findByText('viewer');
    await screen.findByRole('table', { name: 'Attempts' });
    expect(screen.queryByRole('button', { name: 'Cancel task' })).not.toBeInTheDocument();
  });
});

describe('AC-045-11 failures', () => {
  it.each([
    ['/tasks', 'GET /tasks', page([]), 'There are no tasks.'],
    ['/queues', 'GET /queues', json({ items: [] }), 'There are no queues.'],
  ])('says it at %s and tries again', async (path, route, answer, after) => {
    let asked = 0;
    openApp(path, { answers: { [route]: () => (asked++ ? answer() : problem(503)()) } });
    expect(await screen.findByRole('alert')).toHaveTextContent('Aion cannot be reached.');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText(after)).toBeInTheDocument();
  });

  it('asks to wait after a 429', async () => {
    openApp('/queues', { answers: { 'GET /queues': problem(429, { 'retry-after': '7' }) } });
    expect(await screen.findByRole('alert')).toHaveTextContent('Too many requests.');
  });
});
