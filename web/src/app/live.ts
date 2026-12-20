import { useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';

import { useAuth } from '@/lib/auth/context';
import { followEvents } from '@/lib/events/follow';

// One stream of events for the page: what changed is read again (ADR-0142).
export function useLiveUpdates() {
  const { session } = useAuth();
  const queries = useQueryClient();
  useEffect(
    () =>
      followEvents({
        url: `${window.location.origin}/api/v1/events`,
        fetch: (input, init) => window.fetch(new Request(input, init)),
        session,
        onChange: (keys) => {
          for (const queryKey of keys) void queries.invalidateQueries({ queryKey });
        },
        onUnauthorized: () => void session.start(window.location.pathname),
      }),
    [session, queries],
  );
}
