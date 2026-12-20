import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';

import { App } from '@/app/app';
import { createAppRouter } from '@/app/router';
import { browserHost } from '@/lib/auth/host';
import { browserSession } from '@/lib/auth/session';

import './index.css';

const root = document.getElementById('root');
if (root) {
  createRoot(root).render(
    <StrictMode>
      <App router={createAppRouter()} session={browserSession()} host={browserHost()} />
    </StrictMode>,
  );
}
