import { beforeEach, describe, expect, it, vi } from 'vitest';
import { authFetch } from '../stores/auth-store';
import { pairDevice } from './devices';
import { endPairing, makePairingCode, REFLECTOR_PAIRING_ENDPOINT, readPairing } from './pairing';
import { stepUpHeaders } from './stepUp';

vi.mock('../stores/auth-store', () => ({ authFetch: vi.fn() }));
vi.mock('./stepUp', () => ({ stepUpHeaders: vi.fn() }));

const answer = (body: unknown, status = 200): Response =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });

describe('pairing with a reflector', () => {
  beforeEach(() => {
    vi.mocked(authFetch).mockReset();
    vi.mocked(stepUpHeaders).mockReset().mockResolvedValue({ 'X-Confirmed': 'yes' });
  });

  it.each([
    ['readPairing', readPairing, REFLECTOR_PAIRING_ENDPOINT, undefined],
    ['endPairing', endPairing, REFLECTOR_PAIRING_ENDPOINT, { method: 'DELETE' }],
  ])('%s asks its own end of the pairing', async (_name, call, endpoint, init) => {
    vi.mocked(authFetch).mockResolvedValue(answer({ paired: true }));
    await expect(call()).resolves.toEqual({ paired: true });
    expect(authFetch).toHaveBeenCalledExactlyOnceWith(...(init ? [endpoint, init] : [endpoint]));
  });

  it('confirms the password before it makes a code', async () => {
    const headers = { 'X-Confirmed': 'yes' };
    vi.mocked(stepUpHeaders).mockResolvedValue(headers);
    vi.mocked(authFetch).mockResolvedValue(answer({ code: 'CODE' }));

    await expect(makePairingCode('192.0.2.7', 100, 'secret')).resolves.toEqual({ code: 'CODE' });
    expect(stepUpHeaders).toHaveBeenCalledExactlyOnceWith('secret');
    // The password goes to the confirmation only, never with the request.
    expect(authFetch).toHaveBeenCalledExactlyOnceWith(REFLECTOR_PAIRING_ENDPOINT, {
      method: 'POST',
      body: '{"host":"192.0.2.7","maxMbps":100}',
      headers,
    });
  });

  it('does nothing when the password is refused', async () => {
    vi.mocked(stepUpHeaders).mockRejectedValue(new Error('refused'));
    await expect(makePairingCode('192.0.2.7', 0, 'wrong')).rejects.toThrow('refused');
    await expect(pairDevice('b', 'CODE', 'wrong')).rejects.toThrow('refused');
    expect(authFetch).not.toHaveBeenCalled();
  });

  it('confirms the password before it pairs a device', async () => {
    const headers = { 'X-Confirmed': 'yes' };
    vi.mocked(authFetch).mockResolvedValue(answer({ fingerprint: 'AB:CD' }));

    await pairDevice('b', 'CODE', 'secret');
    expect(stepUpHeaders).toHaveBeenCalledExactlyOnceWith('secret');
    expect(authFetch).toHaveBeenCalledExactlyOnceWith('/api/v1/devices/b/pairing', {
      method: 'PUT',
      body: '{"code":"CODE"}',
      headers,
    });
  });

  it('passes on why the daemon refused a code', async () => {
    vi.mocked(authFetch).mockResolvedValue(
      answer({ code: 'invalid_input', message: 'The pairing code is not complete.' }, 400),
    );
    await expect(pairDevice('b', 'CO', 'secret')).rejects.toThrow(
      'The pairing code is not complete.',
    );
  });
});
