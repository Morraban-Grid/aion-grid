import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider } from '@tanstack/react-router';
import { useState } from 'react';

import { createApi } from '@/lib/api/client';
import { AuthContext, type Host } from '@/lib/auth/context';
import type { Session } from '@/lib/auth/session';

import type { AppRouter } from './router';

export function App({
  router,
  session,
  host,
}: {
  router: AppRouter;
  session: Session;
  host: Host;
}) {
  const [queries] = useState(
    () =>
      new QueryClient({
        defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
      }),
  );
  const [auth] = useState(() => ({ session, host, api: createApi(session) }));
  return (
    <AuthContext.Provider value={auth}>
      <QueryClientProvider client={queries}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AuthContext.Provider>
  );
}
