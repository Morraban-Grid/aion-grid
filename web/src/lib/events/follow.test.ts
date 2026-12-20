import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { followEvents } from './follow';

interface Connection {
  token: string;
  signal: AbortSignal;
  send: (text: string) => void;
  end: () => void;
}

function setup() {
  let token: string | null = 'first';
  const listeners = new Set<() => void>();
  const connections: Connection[] = [];
  const answers: number[] = [];
  const onChange = vi.fn();
  const onUnauthorized = vi.fn();
  const fetch = async (_url: string, init: RequestInit) => {
    const status = answers.shift() ?? 200;
    if (status === 0) throw new TypeError('unreachable');
    const stream = new TransformStream<Uint8Array, Uint8Array>();
    const writer = stream.writable.getWriter();
    const signal = init.signal as AbortSignal;
    signal.addEventListener('abort', () => void writer.abort().catch(() => {}));
    connections.push({
      token: new Headers(init.headers).get('authorization') as string,
      signal,
      send: (text) => void writer.write(new TextEncoder().encode(text)),
      end: () => void writer.close(),
    });
    return new Response(status === 200 ? stream.readable : '', { status });
  };
  const stop = followEvents({
    url: '/api/v1/events',
    fetch: fetch as typeof window.fetch,
    session: {
      token: () => token,
      subscribe: (listener) => {
        listeners.add(listener);
        return () => void listeners.delete(listener);
      },
    },
    onChange,
    onUnauthorized,
  });
  const setToken = (next: string | null) => {
    token = next;
    listeners.forEach((listener) => listener());
  };
  return { stop, connections, answers, onChange, onUnauthorized, setToken, listeners };
}

const tick = (ms = 0) => vi.advanceTimersByTimeAsync(ms);
const event = (type: string, data: object = {}) =>
  `event: ${type}\ndata: ${JSON.stringify({ type, at: 'now', data })}\n\n`;

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

describe('AC-045-04 what an event makes old', () => {
  it('reads again the list and the task, the queues, and nothing for a worker', async () => {
    const context = setup();
    await tick();
    const stream = context.connections[0] as Connection;
    expect(stream.token).toBe('Bearer first');
    const message = event('task.status_changed', { task_id: 't1' });
    stream.send(': heartbeat\n\n' + message.slice(0, 20));
    await tick();
    expect(context.onChange).not.toHaveBeenCalled();
    stream.send(message.slice(20));
    await tick();
    expect(context.onChange.mock.calls).toEqual([[[['tasks'], ['task', 't1']]]]);
    await tick(1000);
    stream.send(event('queue.stats') + event('worker.updated'));
    await tick();
    expect(context.onChange.mock.calls[1]).toEqual([[['queues']]]);
    context.stop();
  });

  it('reads at most once a second', async () => {
    const context = setup();
    await tick();
    const stream = context.connections[0] as Connection;
    stream.send(event('task.status_changed', { task_id: 'a' }));
    await tick();
    for (const id of ['b', 'c', 'b']) stream.send(event('task.status_changed', { task_id: id }));
    await tick(999);
    expect(context.onChange).toHaveBeenCalledTimes(1);
    await tick(1);
    expect(context.onChange).toHaveBeenCalledTimes(2);
    expect(context.onChange.mock.calls[1]?.[0]).toEqual([['tasks'], ['task', 'b'], ['task', 'c']]);
    context.stop();
  });
});

const everything = [['tasks'], ['task'], ['queues']];

describe('AC-045-10 a lost stream', () => {
  it('connects again, waiting longer after each failure, and reads everything', async () => {
    const context = setup();
    await tick();
    context.answers.push(503, 0, 429);
    (context.connections[0] as Connection).end();
    await tick(1000);
    expect(context.connections).toHaveLength(2);
    await tick(2000);
    await tick(4000);
    expect(context.connections).toHaveLength(3);
    expect(context.onChange).not.toHaveBeenCalled();
    await tick(7999);
    expect(context.connections).toHaveLength(3);
    await tick(1);
    expect(context.connections).toHaveLength(4);
    expect(context.onChange).toHaveBeenCalledWith(everything);
    context.stop();
  });

  it('connects again after stream.reset and with a renewed token', async () => {
    const context = setup();
    await tick();
    (context.connections[0] as Connection).send(event('stream.reset'));
    await tick(1000);
    expect(context.connections).toHaveLength(2);
    expect((context.connections[0] as Connection).signal.aborted).toBe(true);
    context.setToken('second');
    await tick();
    expect((context.connections[2] as Connection).token).toBe('Bearer second');
    expect(context.onChange).toHaveBeenCalledWith(everything);
    context.stop();
  });

  it('closes when the person logs out or the page is left', async () => {
    const context = setup();
    await tick();
    context.setToken(null);
    await tick(60_000);
    expect(context.connections).toHaveLength(1);
    expect((context.connections[0] as Connection).signal.aborted).toBe(true);
    context.stop();
    expect(context.listeners.size).toBe(0);
  });

  it('asks for a login after a 401 and gives up after a 403', async () => {
    const context = setup();
    await tick();
    context.answers.push(401);
    (context.connections[0] as Connection).end();
    await tick(1000);
    expect(context.onUnauthorized).toHaveBeenCalled();
    context.stop();

    const other = setup();
    other.answers.push(403);
    other.setToken('third');
    await tick(60_000);
    expect(other.connections.length).toBeLessThanOrEqual(2);
    other.stop();
  });
});
