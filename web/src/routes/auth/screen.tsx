import type { ReactNode } from 'react';

import { Button } from '@/components/ui/button';

// The frame of the pages without navigation.
export function Screen({ children }: { children: ReactNode }) {
  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-4 p-6">
      <h1 className="text-2xl font-semibold">Aion-Grid</h1>
      <div className="w-full max-w-sm space-y-3 text-center">{children}</div>
    </main>
  );
}

export function Waiting() {
  return (
    <p role="status" className="text-muted-foreground">
      Signing you in…
    </p>
  );
}

export function Problem({
  text,
  action,
  onClick,
}: {
  text: string;
  action: string;
  onClick: () => void;
}) {
  return (
    <>
      <p role="alert">{text}</p>
      <Button onClick={onClick}>{action}</Button>
    </>
  );
}
