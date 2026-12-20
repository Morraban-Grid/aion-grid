import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { Button } from '@/components/ui/button';
import { State, Table } from '@/components/ui/data';
import { read } from '@/lib/api/problem';
import { useAuth } from '@/lib/auth/context';
import { useIsAdmin } from '@/lib/me';

const headings = [
  'Queue',
  'State',
  'Runtime',
  'Priority',
  'Pending',
  'Active',
  'Scheduled',
  'Retry',
  'Archived',
  'Processed today',
  'Failed today',
  'Latency',
];

export function Queues() {
  const { api } = useAuth();
  const admin = useIsAdmin();
  const queries = useQueryClient();
  const queues = useQuery({ queryKey: ['queues'], queryFn: () => read(api.GET('/queues')) });
  const change = useMutation({
    mutationFn: ({ name, paused }: { name: string; paused: boolean }) => {
      const params = { path: { name } };
      return read(
        paused
          ? api.POST('/queues/{name}/resume', { params })
          : api.POST('/queues/{name}/pause', { params }),
      );
    },
    onSettled: () => queries.invalidateQueries({ queryKey: ['queues'] }),
  });
  const items = queues.data?.items;

  return (
    <div className="space-y-4">
      <h1 className="text-2xl font-semibold">Queues</h1>
      {(queues.error || !items) && (
        <State error={queues.error} retry={() => void queues.refetch()} />
      )}
      {change.error && <p role="alert">{change.error.message}</p>}
      {items?.length === 0 && <p>There are no queues.</p>}
      {!!items?.length && (
        <Table
          name="Queues"
          headings={admin ? ['Queue', 'Action', ...headings.slice(1)] : headings}
        >
          {items.map((queue) => (
            <tr key={queue.name}>
              <th scope="row">{queue.name}</th>
              {admin && (
                <td>
                  <Button
                    disabled={change.isPending}
                    aria-label={`${queue.paused ? 'Resume' : 'Pause'} ${queue.name}`}
                    onClick={() => change.mutate(queue)}
                  >
                    {queue.paused ? 'Resume' : 'Pause'}
                  </Button>
                </td>
              )}
              <td>{queue.paused ? 'paused' : 'running'}</td>
              <td>{queue.runtime}</td>
              <td>{queue.priority}</td>
              <td>{queue.depth.pending}</td>
              <td>{queue.depth.active}</td>
              <td>{queue.depth.scheduled}</td>
              <td>{queue.depth.retry}</td>
              <td>{queue.depth.archived}</td>
              <td>{queue.processed_today}</td>
              <td>{queue.failed_today}</td>
              <td>{queue.latency_seconds.toFixed(1)} s</td>
            </tr>
          ))}
        </Table>
      )}
    </div>
  );
}
