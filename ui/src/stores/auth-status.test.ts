import { describe, expect, it } from 'vitest';
import { parseRecoveryStatus, parseSetupStatus } from './auth-status';

describe('auth-status keeps only host steps the pages can render', () => {
  const READ = {
    file: '/var/lib/stem/setup/setup-code',
    command: 'sudo -u stem cat /var/lib/stem/setup/setup-code',
    shell: 'posix',
  };
  const CREATE = {
    file: '/var/lib/stem/recovery/recover',
    command: 'sudo -u stem touch /var/lib/stem/recovery/recover',
    shell: 'posix',
  };

  it.each([
    { name: 'well-formed steps', setupStep: READ, triggerStep: CREATE, keep: true },
    {
      name: 'an unknown shell',
      setupStep: { ...READ, shell: 'cmd' },
      triggerStep: { ...CREATE, shell: 'cmd' },
      keep: false,
    },
    {
      name: 'an empty command',
      setupStep: { ...READ, command: '' },
      triggerStep: { ...CREATE, command: '' },
      keep: false,
    },
    { name: 'a bare path', setupStep: READ.file, triggerStep: CREATE.file, keep: false },
  ])('$name', ({ setupStep, triggerStep, keep }) => {
    const setup = parseSetupStatus({ needsSetup: true, setupCodeStep: setupStep });
    const recovery = parseRecoveryStatus({ active: false, triggerStep, tokenStep: triggerStep });

    expect(setup.needsSetup).toBe(true);
    expect(setup.setupCodeStep).toEqual(keep ? READ : undefined);
    expect(recovery.triggerStep).toEqual(keep ? CREATE : undefined);
    expect(recovery.tokenStep).toEqual(keep ? CREATE : undefined);
  });
});
