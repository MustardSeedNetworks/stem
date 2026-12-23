import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { fetchTokens } from '../../lib/apiTokens';
import { invalidateCsrfToken } from '../../lib/csrf';
import { useAuthStore } from '../../stores/auth-store';
import { createAccountAdapter } from './adapters';
import { changePassword } from './authApi';
import type { AuthCopyT } from './authCopy';

vi.mock('./authApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./authApi')>()),
  changePassword: vi.fn(),
}));
vi.mock('../../lib/apiTokens', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/apiTokens')>()),
  fetchTokens: vi.fn(),
}));
vi.mock('../../lib/csrf', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/csrf')>()),
  invalidateCsrfToken: vi.fn(),
}));

const t = i18n.t.bind(i18n) as unknown as AuthCopyT;
const signal = new AbortController().signal;
const input = { currentPassword: 'old-password-1', newPassword: 'new-password-2' };

describe('AccountAdapter.changePassword', () => {
  beforeEach(() => {
    useAuthStore.setState({ isAuthenticated: true, loginNotice: null });
  });
  afterEach(() => {
    vi.clearAllMocks();
  });

  it('drops the CSRF token after a change, because the daemon rotated the session', async () => {
    vi.mocked(changePassword).mockResolvedValue(true);
    const recheck = vi.fn();

    await createAccountAdapter(t, recheck, vi.fn()).changePassword(input, signal);

    expect(changePassword).toHaveBeenCalledWith(
      input.currentPassword,
      input.newPassword,
      false,
      signal,
    );
    expect(invalidateCsrfToken).toHaveBeenCalled();
    expect(recheck).not.toHaveBeenCalled();
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('counts the API tokens in force, and says when a change revoked them', async () => {
    const token = { id: 'a', name: 'ci', scope: 'read', hint: 'x', createdAt: '2026-12-01' };
    vi.mocked(fetchTokens).mockResolvedValue({
      tokens: [
        { ...token, scope: 'read' },
        { ...token, id: 'b', scope: 'run', expiresAt: '2026-01-01T00:00:00Z' },
      ],
      limit: 50,
    });
    vi.mocked(changePassword).mockResolvedValue(true);
    const revoked = vi.fn();
    const adapter = createAccountAdapter(t, vi.fn(), revoked);

    await expect(adapter.apiTokens?.count(signal)).resolves.toBe(1);
    expect(adapter.apiTokens?.staying(1)).toBe('1 API token stays active after the change.');

    await adapter.changePassword(input, signal);
    expect(revoked).not.toHaveBeenCalled();
    await adapter.changePassword({ ...input, revokeApiTokens: true }, signal);
    expect(changePassword).toHaveBeenLastCalledWith(
      input.currentPassword,
      input.newPassword,
      true,
      signal,
    );
    expect(revoked).toHaveBeenCalledOnce();
  });

  it('re-checks the sign-in gate when the change left this browser signed out', async () => {
    vi.mocked(changePassword).mockResolvedValue(false);
    const recheck = vi.fn();

    await createAccountAdapter(t, recheck, vi.fn()).changePassword(input, signal);

    expect(invalidateCsrfToken).toHaveBeenCalled();
    expect(recheck).toHaveBeenCalledOnce();
    const { isAuthenticated, loginNotice } = useAuthStore.getState();
    expect(isAuthenticated).toBe(false);
    expect(loginNotice).toBe(t('security:account.signInAgain'));
  });

  it('leaves the token and the gate alone when the change is refused', async () => {
    const refusal = { code: 'permission_denied', message: 'wrong', field: 'password' };
    vi.mocked(changePassword).mockRejectedValue(refusal);
    const recheck = vi.fn();

    await expect(
      createAccountAdapter(t, recheck, vi.fn()).changePassword(input, signal),
    ).rejects.toBe(refusal);

    expect(invalidateCsrfToken).not.toHaveBeenCalled();
    expect(recheck).not.toHaveBeenCalled();
  });
});
