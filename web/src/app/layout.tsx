import { Link, Outlet } from '@tanstack/react-router';
import { Menu, Moon, Sun } from 'lucide-react';
import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { useTheme } from '@/lib/theme';

import { Account } from './account';
import { useLiveUpdates } from './live';
import { screens } from './screens';

export function Layout() {
  const { dark, toggle } = useTheme();
  const [open, setOpen] = useState(false);
  useLiveUpdates();

  return (
    <div className="min-h-screen md:flex">
      <header className="flex items-center justify-between gap-2 border-b border-border p-3 md:w-56 md:flex-col md:items-stretch md:justify-start md:border-r md:border-b-0">
        <span className="font-semibold">Aion-Grid</span>
        <div className="flex items-center gap-1 md:order-last md:mt-auto md:flex-wrap">
          <Account />
          <Button
            variant="ghost"
            size="icon"
            onClick={toggle}
            aria-label={dark ? 'Switch to light theme' : 'Switch to dark theme'}
          >
            {dark ? <Sun aria-hidden /> : <Moon aria-hidden />}
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="md:hidden"
            aria-label="Menu"
            aria-expanded={open}
            aria-controls="navigation"
            onClick={() => setOpen(!open)}
          >
            <Menu aria-hidden />
          </Button>
        </div>
      </header>
      <nav
        id="navigation"
        aria-label="Sections"
        className={`${open ? 'block' : 'hidden'} border-b border-border p-3 md:block md:w-52 md:border-r md:border-b-0`}
      >
        <ul className="space-y-1">
          {screens.map((screen) => (
            <li key={screen.path}>
              <Link
                to={screen.path}
                // On a narrow screen the navigation closes when a screen is chosen.
                onClick={() => setOpen(false)}
                className="block rounded-md px-3 py-2 text-sm hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none aria-[current=page]:bg-accent aria-[current=page]:font-medium"
              >
                {screen.title}
              </Link>
            </li>
          ))}
        </ul>
      </nav>
      <main className="min-w-0 flex-1 p-6">
        <Outlet />
      </main>
    </div>
  );
}
