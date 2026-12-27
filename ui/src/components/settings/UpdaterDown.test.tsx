/**
 * UpdaterDown.test.tsx: the message follows the daemon. The page asks again
 * while Settings is open, and what helps can change under the same title.
 */

import { render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import i18n from '../../i18n';
import type { UpdateState } from '../../types/generated/update-state';
import { UpdaterDown } from './UpdaterDown';

type Updater = NonNullable<UpdateState['updater']>;

function stateWith(updater: Updater | null): UpdateState {
  return {
    settings: { mode: 'check', source: 'github' },
    availability: null,
    lastAttempt: null,
    cutShort: false,
    rollback: { version: '0.45.0', replacedBy: '0.45.1', at: '2026-12-16T12:00:00Z' },
    undone: null,
    pendingAction: null,
    runActive: false,
    waitingFor: null,
    updater,
  };
}

const shown = () => screen.queryByTestId('settings-update-updater-down');
const command = (which: 'log' | 'fix') => screen.queryByTestId(`settings-update-updater-${which}`);

const off: Updater = { state: 'off', name: 'stem-update.path', fix: 'enable-it', shell: 'posix' };
const failed: Updater = { ...off, state: 'failed', fix: 'start-it', log: 'show-log' };

describe('UpdaterDown', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });

  it('changes with what the daemon says next, until the updater works', () => {
    const { rerender } = render(<UpdaterDown state={stateWith(off)} />);
    const next = (updater: Updater | null) => rerender(<UpdaterDown state={stateWith(updater)} />);
    expect(shown()).toHaveTextContent('is switched off (stem-update.path)');
    expect(command('fix')).toHaveTextContent('enable-it');
    expect(command('log')).toBeNull();

    // The same answer again leaves the message as it is.
    const before = shown()?.innerHTML;
    next({ ...off });
    expect(shown()?.innerHTML).toBe(before);

    next(failed);
    expect(shown()).toHaveTextContent('did not start (stem-update.path)');
    expect(command('log')).toHaveTextContent('show-log');
    expect(command('fix')).toHaveTextContent('start-it');

    next({ ...failed, log: 'show-other-log' });
    expect(command('log')).toHaveTextContent('show-other-log');
    expect(command('fix')).toHaveTextContent('start-it');

    next({ ...failed, name: 'other.path' });
    expect(shown()).toHaveTextContent('did not start (other.path)');

    next({ state: 'missing', name: 'stem-update.path' });
    expect(shown()).toHaveTextContent('is missing (stem-update.path)');
    expect(command('log')).toBeNull();
    expect(command('fix')).toBeNull();

    next(null);
    expect(shown()).toBeNull();
  });

  it.each([
    [{ ...off, shell: 'powershell-admin' }, 'In PowerShell run as administrator'],
    [off, 'In a terminal on the Stem host'],
  ] as const)('says where to run the command: %o', (updater, where) => {
    render(<UpdaterDown state={stateWith(updater)} />);
    expect(shown()).toHaveTextContent(where);
  });

  it('shows the log alone when no command starts the updater again', () => {
    render(<UpdaterDown state={stateWith({ ...failed, fix: undefined })} />);
    expect(command('log')).toHaveTextContent('show-log');
    expect(command('fix')).toBeNull();
    expect(shown()).not.toHaveTextContent('Then start it again');
  });

  it('says nothing where neither an update nor a rollback is offered', () => {
    render(<UpdaterDown state={{ ...stateWith(off), rollback: null }} />);
    expect(shown()).toBeNull();
  });

  it('changes its language with the page', async () => {
    const { rerender } = render(<UpdaterDown state={stateWith(failed)} />);
    const english = shown()?.textContent;
    await i18n.changeLanguage('es');
    rerender(<UpdaterDown state={stateWith(failed)} />);

    expect(shown()?.textContent).not.toBe(english);
    expect(shown()).toHaveTextContent('stem-update.path');
    expect(command('log')).toHaveTextContent('show-log');
    expect(command('fix')).toHaveTextContent('start-it');
  });
});
