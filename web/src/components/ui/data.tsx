// What the screens with data share.
import type { ReactNode } from 'react';

import { Button } from './button';

export const field =
  'rounded-md border border-border bg-background px-3 py-2 text-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none';

export const time = (value: string | null) => (value ? new Date(value).toLocaleString() : '—');

// A table that scrolls on a narrow screen.
export function Table({
  name,
  headings,
  children,
}: {
  name: string;
  headings: string[];
  children: ReactNode;
}) {
  return (
    <div className="overflow-x-auto" tabIndex={0} role="region" aria-label={`${name}, scrollable`}>
      <table className="w-full text-left text-sm [&_td]:border-t [&_td]:border-border [&_td]:p-2 [&_th]:p-2 [&_tbody_th]:border-t [&_tbody_th]:border-border">
        <caption className="sr-only">{name}</caption>
        <thead>
          <tr>
            {headings.map((heading) => (
              <th key={heading} scope="col">
                {heading}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  );
}

// Loading, or what went wrong with a way to try again. What was read before stays on the screen.
export function State({ error, retry }: { error: Error | null; retry: () => void }) {
  if (!error) {
    return (
      <p role="status" className="text-muted-foreground">
        Loading…
      </p>
    );
  }
  return (
    <div className="flex flex-wrap items-center gap-3">
      <p role="alert">{error.message}</p>
      <Button onClick={retry}>Try again</Button>
    </div>
  );
}
