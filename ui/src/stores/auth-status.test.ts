import { describe, expect, it } from 'vitest';
import { parseRecoveryStatus, parseSetupStatus } from './auth-status';

describe('auth-status accepts only statuses the pages can render', () => {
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
  const EXPIRES = '2026-12-17T18:15:00Z';

  it('keeps a pending setup and an active recovery', () => {
    const setup = {
      needsSetup: true,
      defaultUsername: 'admin',
      setupCodeStep: READ,
      expiresAt: EXPIRES,
    };
    const recovery = { active: true, triggerStep: CREATE, tokenStep: READ, expiresAt: EXPIRES };

    expect(parseSetupStatus(setup)).toEqual(setup);
    expect(parseRecoveryStatus(recovery)).toEqual(recovery);
  });

  it('keeps the bare claimed and unclaimed answers', () => {
    expect(parseSetupStatus({ needsSetup: false })).toEqual({ needsSetup: false });
    expect(parseRecoveryStatus({ active: false })).toEqual({ active: false });
  });

  it.each([
    { name: 'an unknown shell', step: { ...READ, shell: 'cmd' }, expiresAt: EXPIRES },
    { name: 'an empty command', step: { ...READ, command: '' }, expiresAt: EXPIRES },
    { name: 'a bare path', step: READ.file, expiresAt: EXPIRES },
    { name: 'an expiry that is not a time', step: READ, expiresAt: 'soon' },
  ])('drops a status with $name', ({ step, expiresAt }) => {
    expect(parseSetupStatus({ needsSetup: true, setupCodeStep: step, expiresAt })).toBeNull();
    expect(parseRecoveryStatus({ active: true, tokenStep: step, expiresAt })).toBeNull();
  });
});
