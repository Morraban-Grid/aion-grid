import { createContext, useContext } from 'react';

import type { Api } from '@/lib/api/client';

import type { Session } from './session';

// What the pages need from the browser around them.
export interface Host {
  // The page runs in the hidden frame that renews the token.
  inFrame: boolean;
  go: (url: string) => void;
  tellParent: (data: { callback: string } | { loginRequired: true }) => void;
}

export interface Auth {
  session: Session;
  host: Host;
  api: Api;
}

export const AuthContext = createContext<Auth | null>(null);

export function useAuth(): Auth {
  const auth = useContext(AuthContext);
  if (!auth) throw new Error('there is no session');
  return auth;
}
