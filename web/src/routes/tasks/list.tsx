import { useInfiniteQuery } from '@tanstack/react-query';
import { Link, useRouter, useRouterState } from '@tanstack/react-router';
import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { field, State, Table, time } from '@/components/ui/data';
import { read } from '@/lib/api/problem';
import type { components } from '@/lib/api/schema';
import { useAuth } from '@/lib/auth/context';
import { useIsAdmin } from '@/lib/me';

import { NewTask, useTaskTypes } from './new-task';

type Status = components['schemas']['Status'];
type Priority = components['schemas']['Priority'];

const statuses: Status[] = [
  'pending',
  'scheduled',
  'queued',
  'running',
  'retrying',
  'succeeded',
  'failed',
  'dead',
  'cancelled',
];
export const priorities: Priority[] = ['critical', 'high', 'default', 'low'];
const filters = ['status', 'type', 'priority'] as const;

function Filter({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: string;
  options: string[];
  onChange: (value: string) => void;
}) {
  return (
    <label className="text-sm">
      <span className="block font-medium">{label}</span>
      <select className={field} value={value} onChange={(event) => onChange(event.target.value)}>
        <option value="">All</option>
        {options.map((option) => (
          <option key={option}>{option}</option>
        ))}
      </select>
    </label>
  );
}

export function TaskList() {
  const { api } = useAuth();
  const router = useRouter();
  const admin = useIsAdmin();
  const [writing, setWriting] = useState(false);
  const search = useRouterState({ select: (state) => state.location.searchStr });
  const chosen = new URLSearchParams(search);
  const query = Object.fromEntries(
    filters.flatMap((name) => (chosen.get(name) ? [[name, chosen.get(name) as string]] : [])),
  ) as { status?: Status; type?: string; priority?: Priority };
  const types = useTaskTypes();

  const tasks = useInfiniteQuery({
    queryKey: ['tasks', query],
    queryFn: ({ pageParam }) =>
      read(api.GET('/tasks', { params: { query: { ...query, cursor: pageParam } } })),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor ?? undefined,
  });
  const items = tasks.data?.pages.flatMap((page) => page.items);

  function choose(name: string, value: string) {
    const next = new URLSearchParams(chosen);
    if (value) next.set(name, value);
    else next.delete(name);
    router.history.push(next.size ? `/tasks?${next}` : '/tasks');
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-2xl font-semibold">Tasks</h1>
        {admin && (
          <Button aria-expanded={writing} onClick={() => setWriting(!writing)}>
            New task
          </Button>
        )}
      </div>
      {admin && writing && <NewTask />}
      <div className="flex flex-wrap gap-3">
        <Filter
          label="Status"
          value={query.status ?? ''}
          options={statuses}
          onChange={(value) => choose('status', value)}
        />
        <Filter
          label="Type"
          value={query.type ?? ''}
          options={types.data?.items.map((type) => type.name) ?? []}
          onChange={(value) => choose('type', value)}
        />
        <Filter
          label="Priority"
          value={query.priority ?? ''}
          options={priorities}
          onChange={(value) => choose('priority', value)}
        />
      </div>
      {(tasks.error || !items) && <State error={tasks.error} retry={() => void tasks.refetch()} />}
      {items?.length === 0 && <p>There are no tasks.</p>}
      {!!items?.length && (
        <Table
          name="Tasks"
          headings={['Task', 'Type', 'Status', 'Priority', 'Attempts', 'Created']}
        >
          {items.map((task) => (
            <tr key={task.id}>
              <td>
                <Link to="/tasks/$taskId" params={{ taskId: task.id }} className="underline">
                  {task.id}
                </Link>
              </td>
              <td>{task.type}</td>
              <td>{task.status}</td>
              <td>{task.priority}</td>
              <td>{task.attempt_count}</td>
              <td>{time(task.created_at)}</td>
            </tr>
          ))}
        </Table>
      )}
      {tasks.hasNextPage && (
        <Button disabled={tasks.isFetchingNextPage} onClick={() => void tasks.fetchNextPage()}>
          Load more
        </Button>
      )}
    </div>
  );
}
