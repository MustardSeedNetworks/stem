/**
 * Auth-store checkStatuses: a setup/status 503 is kept as the reason setup
 * cannot be offered, and a daemon that does not answer is not an unhandled
 * rejection. Split from auth-store.test.ts, which is at its size limit.
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useAuthStore } from './auth-store';

vi.mock('../utils/logger', () => ({ logError: vi.fn(), logWarn: vi.fn() }));

afterEach(() => {
  vi.restoreAllMocks();
});

describe('auth-store: checkStatuses', () => {
  it("keeps the daemon's reason when setup cannot be offered", async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) =>
      Promise.resolve(
        String(input).includes('/setup/status')
          ? Response.json(
              {
                code: 'unavailable',
                message:
                  'Setup is unavailable: the service could not write the one-time setup code.',
                hint: 'Run `stem setup --generate-password`.',
              },
              { status: 503 },
            )
          : Response.json({ active: false }),
      ),
    );
    useAuthStore.setState({ setupStatus: null, setupError: null, setupChecked: false });

    await useAuthStore.getState().checkStatuses();

    const { setupError, setupStatus, setupChecked } = useAuthStore.getState();
    expect(setupChecked).toBe(true);
    expect(setupStatus).toBeNull();
    expect(setupError?.code).toBe('unavailable');
    expect(setupError?.hint).toContain('stem setup --generate-password');
  });

  it('settles when the daemon cannot be reached', async () => {
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('Failed to fetch'));
    useAuthStore.setState({ setupStatus: null, setupError: null, setupChecked: false });

    await expect(useAuthStore.getState().checkStatuses()).resolves.toBeUndefined();

    expect(useAuthStore.getState().setupChecked).toBe(true);
  });
});
