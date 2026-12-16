/**
 * HostStepCommand.test.tsx — one host step: why, where to run it, the command.
 *
 * The shell wording comes from the daemon's step, never from the browser's
 * platform: a Windows laptop administering a Linux host still needs a terminal.
 */
import type { HostStep } from '@mustardseednetworks/auth-ui/hoststep';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { HostStepCommand } from './HostStepCommand';

const LINUX: HostStep = {
  file: '/var/lib/stem/setup/setup-code',
  command: 'sudo -u stem cat /var/lib/stem/setup/setup-code',
  shell: 'posix',
};
const MACOS: HostStep = {
  file: '/usr/local/stem/setup/setup-code',
  command: 'sudo cat /usr/local/stem/setup/setup-code',
  shell: 'posix',
};
const WINDOWS: HostStep = {
  file: 'C:\\ProgramData\\stem\\recovery\\recover',
  command: "New-Item -ItemType File -Path 'C:\\ProgramData\\stem\\recovery\\recover'",
  shell: 'powershell-admin',
};

beforeEach(async () => {
  await i18n.changeLanguage('en');
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('HostStepCommand', () => {
  it.each([
    { host: 'Linux', step: LINUX, shell: 'Run this in a terminal on the Stem host:' },
    { host: 'macOS', step: MACOS, shell: 'Run this in a terminal on the Stem host:' },
    {
      host: 'Windows',
      step: WINDOWS,
      shell: 'Run this in PowerShell as administrator on the Stem host:',
    },
  ])(
    'shows the reason, where to run it and the exact command for a $host host',
    ({ step, shell }) => {
      render(<HostStepCommand step={step} reason="Why this is on the host." testId="step" />);

      expect(screen.getByTestId('step')).toHaveTextContent('Why this is on the host.');
      expect(screen.getByTestId('step-shell')).toHaveTextContent(shell);
      expect(screen.getByTestId('step-command').textContent).toBe(step.command);
    },
  );

  it('copies the command, not the file', async () => {
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    render(<HostStepCommand step={LINUX} reason="r" testId="step" />);

    fireEvent.click(screen.getByTestId('step-copy'));

    expect(writeText).toHaveBeenCalledWith(LINUX.command);
    await waitFor(() => expect(screen.getByTestId('step-copy')).toHaveTextContent('Copied'));
  });

  it('leaves the command selectable when the clipboard refuses', async () => {
    const writeText = vi.fn(async () => {
      throw new Error('denied');
    });
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    render(<HostStepCommand step={LINUX} reason="r" testId="step" />);

    fireEvent.click(screen.getByTestId('step-copy'));

    await waitFor(() => expect(writeText).toHaveBeenCalled());
    expect(screen.getByTestId('step-copy')).toHaveTextContent('Copy');
    expect(screen.getByTestId('step-command')).toHaveClass('select-all');
  });
});
