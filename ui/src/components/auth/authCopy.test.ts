import { beforeEach, describe, expect, it } from 'vitest';
import i18n from '../../i18n';
import {
  type AuthCopyT,
  accountCopy,
  authGateCopy,
  fileRecoveryCopy,
  passkeyRecoveryCopy,
  signInCopy,
} from './authCopy';

const t = i18n.t.bind(i18n) as unknown as AuthCopyT;

beforeEach(async () => {
  await i18n.changeLanguage('en');
});

describe.each([
  ['sign-in', () => signInCopy(t).rateLimited],
  ['file recovery', () => fileRecoveryCopy(t).rateLimited],
  ['passkey recovery', () => passkeyRecoveryCopy(t).rateLimited],
  ['account', () => accountCopy(t).rateLimited],
])('%s rate-limit copy', (_screen, rateLimited) => {
  it('names the wait, in the singular for one second', () => {
    expect(rateLimited()(1)).toBe('Too many attempts. Try again in 1 second.');
  });

  it('names the wait, in the plural otherwise', () => {
    expect(rateLimited()(30)).toBe('Too many attempts. Try again in 30 seconds.');
  });

  it('says to wait when the daemon gave no retry time', () => {
    expect(rateLimited()(undefined)).toBe('Too many attempts. Wait a moment and try again.');
  });
});

describe('file recovery copy', () => {
  it('shows the token expiry as a clock time', () => {
    const at = new Date(2030, 0, 2, 15, 45);

    const text = fileRecoveryCopy(t).expires(at);

    expect(text).toBe(
      `The token stops working at ${at.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}.`,
    );
  });

  it('has a command for each host shell', () => {
    const { triggerStep, tokenStep } = fileRecoveryCopy(t);

    expect(triggerStep.posix).not.toBe(triggerStep['powershell-admin']);
    expect(tokenStep.posix).not.toBe(tokenStep['powershell-admin']);
  });
});

describe('account copy', () => {
  const at = new Date(2030, 5, 7, 8, 9);
  const stamp = at.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });

  it('dates a passkey by when it was added and last used', () => {
    const { passkeys } = accountCopy(t);

    expect(passkeys.created(at)).toBe(`Added ${stamp}`);
    expect(passkeys.lastUsed(at)).toBe(`Last used ${stamp}`);
  });

  it('names the passkey being removed', () => {
    expect(accountCopy(t).passkeys.removeConfirm('Work laptop')).toBe(
      'Remove "Work laptop"? Your password still works to sign in.',
    );
  });
});

describe('auth gate copy', () => {
  it('has checking, unreachable and retry text', () => {
    const copy = authGateCopy(t);

    expect(copy.checking).not.toBe('');
    expect(copy.unreachable).not.toBe('');
    expect(copy.retry).not.toBe('');
    expect(copy.checking).not.toContain('security:');
  });
});
