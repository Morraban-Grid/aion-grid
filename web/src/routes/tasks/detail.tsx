import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useParams } from '@tanstack/react-router';
import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { State, Table, time } from '@/components/ui/data';
import { ApiError, read } from '@/lib/api/problem';
import { useAuth } from '@/lib/auth/context';
import { useIsAdmin } from '@/lib/me';

const ended = ['succeeded', 'failed', 'dead', 'cancelled'];

function Cancel({ id }: { id: string }) {
  const { api } = useAuth();
  const queries = useQueryClient();
  const [asking, setAsking] = useState(false);
  const cancel = useMutation({
    mutationFn: () => read(api.POST('/tasks/{id}/cancel', { params: { path: { id } } })),
    // Also after a refusal: the task may have changed meanwhile.
    onSettled: () => {
      setAsking(false);
      void queries.invalidateQueries({ queryKey: ['task', id] });
    },
  });
  return (
    <div className="flex flex-wrap items-center gap-2">
      {asking ? (
        <>
          <span>Cancel this task?</span>
          <Button disabled={cancel.isPending} onClick={() => cancel.mutate()}>
            Yes, cancel it
          </Button>
          <Button variant="ghost" onClick={() => setAsking(false)}>
            Keep it
          </Button>
        </>
      ) : (
        <Button onClick={() => setAsking(true)}>Cancel task</Button>
      )}
      {cancel.isSuccess && <p role="status">Cancellation requested.</p>}
      {cancel.error && <p role="alert">{cancel.error.message}</p>}
    </div>
  );
}

function Block({ title, value }: { title: string; value: unknown }) {
  return (
    <section>
      <h2 className="font-semibold">{title}</h2>
      <pre className="overflow-auto rounded-md border border-border p-3 text-sm">
        {typeof value === 'string' ? value : JSON.stringify(value, null, 2)}
      </pre>
    </section>
  );
}

export function TaskDetail() {
  const { api } = useAuth();
  const admin = useIsAdmin();
  const { taskId: id } = useParams({ strict: false }) as { taskId: string };
  const query = useQuery({
    queryKey: ['task', id],
    queryFn: async () => {
      const params = { path: { id } };
      const [task, attempts] = await Promise.all([
        read(api.GET('/tasks/{id}', { params })),
        read(api.GET('/tasks/{id}/executions', { params })),
      ]);
      return { task, attempts: attempts.items };
    },
  });
  const missing = query.error instanceof ApiError && [404, 422].includes(query.error.status);
  const { task, attempts = [] } = query.data ?? {};

  return (
    <div className="space-y-4">
      <p>
        <Link to="/tasks" className="underline">
          All tasks
        </Link>
      </p>
      <h1 className="text-2xl font-semibold break-all">Task {id}</h1>
      {missing ? (
        <p>The task does not exist.</p>
      ) : (
        (query.error || !task) && <State error={query.error} retry={() => void query.refetch()} />
      )}
      {task && (
        <>
          <dl className="grid grid-cols-2 gap-x-4 gap-y-1 text-sm md:grid-cols-4">
            {[
              ['Status', task.status],
              ['Type', task.type],
              ['Priority', task.priority],
              ['Attempts', `${task.attempt_count} (retries allowed: ${task.max_retries})`],
              ['Created', time(task.created_at)],
              ['Runs after', time(task.process_at)],
              ['Finished', time(task.finished_at)],
              ['Timeout', `${task.timeout_seconds} s`],
            ].map(([term, value]) => (
              <div key={term}>
                <dt className="text-muted-foreground">{term}</dt>
                <dd>{value}</dd>
              </div>
            ))}
          </dl>
          {admin && !ended.includes(task.status) && <Cancel id={id} />}
          {task.last_error && <Block title="Last error" value={task.last_error} />}
          <Block title="Payload" value={task.payload} />
          {task.result != null && <Block title="Result" value={task.result} />}
          {!!task.result_refs?.length && <Block title="Result files" value={task.result_refs} />}
          <h2 className="font-semibold">Attempts</h2>
          {attempts.length === 0 ? (
            <p>No worker has taken this task yet.</p>
          ) : (
            <Table
              name="Attempts"
              headings={['Attempt', 'Worker', 'Started', 'Finished', 'Outcome', 'Error']}
            >
              {attempts.map((attempt) => (
                <tr key={attempt.id}>
                  <td>{attempt.attempt_number}</td>
                  <td>{attempt.worker_id}</td>
                  <td>{time(attempt.started_at)}</td>
                  <td>{time(attempt.finished_at)}</td>
                  <td>{attempt.outcome ?? 'running'}</td>
                  <td>{attempt.error ?? '—'}</td>
                </tr>
              ))}
            </Table>
          )}
        </>
      )}
    </div>
  );
}
