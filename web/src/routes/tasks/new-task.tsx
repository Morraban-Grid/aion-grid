import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useRouter } from '@tanstack/react-router';
import { useRef, useState, type FormEvent } from 'react';

import { Button } from '@/components/ui/button';
import { field, State } from '@/components/ui/data';
import { read } from '@/lib/api/problem';
import type { components } from '@/lib/api/schema';
import { useAuth } from '@/lib/auth/context';

import { examples } from './examples';
import { priorities } from './list';

type Submit = components['schemas']['SubmitTask'];

export function useTaskTypes() {
  const { api } = useAuth();
  return useQuery({
    queryKey: ['task-types'],
    queryFn: () => read(api.GET('/task-types')),
    staleTime: Infinity,
  });
}

function asObject(text: string): Record<string, never> {
  let value: unknown = null;
  try {
    value = JSON.parse(text);
  } catch {
    // The same message as for a value that is not an object.
  }
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    throw new Error('The payload must be a JSON object.');
  }
  return value as Record<string, never>;
}

export function NewTask() {
  const { api } = useAuth();
  const router = useRouter();
  const queries = useQueryClient();
  const types = useTaskTypes();
  const [chosen, setChosen] = useState('');
  const [priority, setPriority] = useState('');
  const [payload, setPayload] = useState('{}');
  // The same task written twice is sent with the same key, so that it is created once.
  const sent = useRef({ content: '', key: '' });
  const type = types.data?.items.find((t) => t.name === chosen) ?? types.data?.items[0];

  const submit = useMutation({
    mutationFn: async () => {
      const body: Submit = { type: type?.name ?? '', payload: asObject(payload) };
      if (priority) body.priority = priority as Submit['priority'];
      const content = JSON.stringify(body);
      if (sent.current.content !== content) sent.current = { content, key: crypto.randomUUID() };
      return read(
        api.POST('/tasks', {
          body,
          params: { header: { 'Idempotency-Key': sent.current.key } },
        }),
      );
    },
    onSuccess: (task) => {
      void queries.invalidateQueries({ queryKey: ['tasks'] });
      void router.navigate({ to: '/tasks/$taskId', params: { taskId: task.id } });
    },
  });

  if (!type) return <State error={types.error} retry={() => void types.refetch()} />;

  function send(event: FormEvent) {
    event.preventDefault();
    submit.mutate();
  }

  return (
    <form
      onSubmit={send}
      aria-label="New task"
      className="max-w-xl space-y-3 rounded-md border border-border p-4"
    >
      <div className="flex flex-wrap gap-3">
        <label className="text-sm font-medium">
          <span className="block">Type of the task</span>
          <select
            className={field}
            value={type.name}
            onChange={(event) => setChosen(event.target.value)}
          >
            {types.data?.items.map((t) => (
              <option key={t.name}>{t.name}</option>
            ))}
          </select>
        </label>
        <label className="text-sm font-medium">
          <span className="block">Priority of the task</span>
          <select
            className={field}
            value={priority}
            onChange={(event) => setPriority(event.target.value)}
          >
            <option value="">Of the type ({type.default_priority})</option>
            {priorities.map((p) => (
              <option key={p}>{p}</option>
            ))}
          </select>
        </label>
      </div>
      <label className="block text-sm font-medium">
        Payload (JSON)
        <textarea
          className={`${field} block w-full font-mono`}
          rows={6}
          value={payload}
          onChange={(event) => setPayload(event.target.value)}
        />
      </label>
      <details className="text-sm">
        <summary>Schema of the payload</summary>
        <pre className="max-h-60 overflow-auto">{JSON.stringify(type.schema, null, 2)}</pre>
      </details>
      {submit.error && <p role="alert">{submit.error.message}</p>}
      <div className="flex gap-2">
        <Button type="submit" disabled={submit.isPending}>
          Submit
        </Button>
        {examples[type.name] && (
          <Button
            type="button"
            variant="ghost"
            onClick={() => setPayload(JSON.stringify(examples[type.name], null, 2))}
          >
            Use an example
          </Button>
        )}
      </div>
    </form>
  );
}
