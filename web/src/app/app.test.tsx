import { act, fireEvent, screen } from '@testing-library/react';
import { readFileSync } from 'node:fs';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { openApp } from '@/test/app';
import { systemPrefers } from '@/test/system';

import { screens } from './router';

const themeScript = readFileSync('public/theme.js', 'utf8');
const applyStored = () => new Function(themeScript)();
const isDark = () => document.documentElement.classList.contains('dark');

async function open(path: string) {
  const { router } = openApp(path);
  await screen.findByRole('navigation');
  return router;
}

beforeEach(() => {
  localStorage.clear();
  document.documentElement.classList.remove('dark');
  systemPrefers(false);
  window.scrollTo = () => {};
});

describe('AC-042-04 navigation', () => {
  it('offers only the screens that exist (AC-045-12)', () => {
    expect(screens.map((s) => s.title)).toEqual(['Tasks', 'Queues']);
  });

  it('shows the tasks at the first address (AC-045-12)', async () => {
    const router = await open('/');
    expect(router.state.location.pathname).toBe('/tasks');
  });

  it.each(screens)('shows $title when $path is opened directly', async ({ path, title }) => {
    await open(path);
    expect(await screen.findByRole('heading', { level: 1, name: title })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: title })).toHaveAttribute('aria-current', 'page');
  });

  it('moves between screens with the links', async () => {
    const router = await open('/');
    fireEvent.click(screen.getByRole('link', { name: 'Queues' }));
    expect(await screen.findByRole('heading', { level: 1, name: 'Queues' })).toBeInTheDocument();
    expect(router.state.location.pathname).toBe('/queues');
  });

  it('says that an unknown address does not exist', async () => {
    await open('/nothing-here');
    expect(await screen.findByRole('heading', { name: 'Page not found' })).toBeInTheDocument();
  });
});

describe('AC-042-05 themes', () => {
  const button = () => screen.getByRole('button', { name: /switch to (dark|light) theme/i });

  it('follows the system until the person picks', async () => {
    const change = systemPrefers(true);
    applyStored();
    expect(isDark()).toBe(true);
    await open('/');
    act(() => change(false));
    expect(isDark()).toBe(false);
    expect(button()).toHaveAccessibleName('Switch to dark theme');
  });

  it('applies a choice at once and keeps it after a reload', async () => {
    const change = systemPrefers(false);
    await open('/');
    fireEvent.click(button());
    expect(isDark()).toBe(true);
    act(() => change(false));
    expect(isDark(), 'the choice wins over the system').toBe(true);
    document.documentElement.classList.remove('dark');
    applyStored();
    expect(isDark()).toBe(true);
  });

  it('works for the visit when the storage cannot be used', async () => {
    const blocked = () => {
      throw new Error('blocked');
    };
    const get = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(blocked);
    const set = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(blocked);
    applyStored();
    await open('/');
    fireEvent.click(button());
    expect(isDark()).toBe(true);
    get.mockRestore();
    set.mockRestore();
  });
});

describe('AC-042-06 keyboard and narrow screens', () => {
  it('has a named button that opens and closes the navigation', async () => {
    await open('/');
    const menu = screen.getByRole('button', { name: 'Menu' });
    expect(menu).toHaveAttribute('aria-expanded', 'false');
    expect(menu.getAttribute('aria-controls')).toBe(screen.getByRole('navigation').id);
    fireEvent.click(menu);
    expect(menu).toHaveAttribute('aria-expanded', 'true');
    fireEvent.click(screen.getByRole('link', { name: 'Queues' }));
    await screen.findByRole('heading', { level: 1, name: 'Queues' });
    expect(menu).toHaveAttribute('aria-expanded', 'false');
  });

  it('is made of links and buttons that take the focus', async () => {
    await open('/');
    for (const element of [...screen.getAllByRole('link'), ...screen.getAllByRole('button')]) {
      element.focus();
      expect(element).toHaveFocus();
      expect(element).toHaveAccessibleName();
    }
  });
});
