import { describe, expect, it } from 'vitest';
import {
  ApiFailure,
  clientFailure,
  failureFromResponse,
  throwIfFailed,
  toActionError,
} from './apiError';

function reply(status: number, body: string, headers: Record<string, string> = {}): Response {
  return new Response(body, { status, headers });
}

describe('failureFromResponse', () => {
  it('reads the new body: message, hint, field and request id', async () => {
    const error = await failureFromResponse(
      reply(
        400,
        JSON.stringify({
          code: 'invalid_input',
          message: 'The licence key is malformed.',
          hint: 'Copy it again from the email.',
          field: 'licenseKey',
          requestId: 'req-1',
        }),
      ),
    );
    expect(error).toMatchObject({
      code: 'invalid_input',
      message: 'The licence key is malformed.',
      hint: 'Copy it again from the email.',
      field: 'licenseKey',
      requestId: 'req-1',
    });
  });

  it('reads the older envelope by its message', async () => {
    const error = await failureFromResponse(
      reply(
        400,
        JSON.stringify({
          error: 'Bad Request',
          code: 'BAD_REQUEST',
          message: 'No test is currently running',
        }),
      ),
    );
    expect(error.message).toBe('No test is currently running');
    expect(error.code).toBe('invalid_input');
  });

  it('maps the 402 feature gate: feature in the message, upgrade instruction as the hint', async () => {
    const error = await failureFromResponse(
      reply(
        402,
        JSON.stringify({
          error: 'Feature requires a higher tier',
          code: 'TIER_TOO_LOW',
          requiredFeature: 'rfc2544',
          upgradeMessage: 'Start a 14-day Pro trial with `stem license --trial`.',
        }),
      ),
    );
    expect(error.code).toBe('precondition');
    expect(error.message).toContain('rfc2544');
    expect(error.hint).toBe('Start a 14-day Pro trial with `stem license --trial`.');
  });

  it('needs no special case for the 422 precondition the new daemon sends', async () => {
    const error = await failureFromResponse(
      reply(
        422,
        JSON.stringify({
          code: 'precondition',
          message: 'rfc2544 needs Stem Pro.',
          hint: 'Run `stem license --trial`.',
          requestId: 'req-2',
        }),
      ),
    );
    expect(error).toMatchObject({ code: 'precondition', hint: 'Run `stem license --trial`.' });
  });

  it('uses a short plain-text body as the message', async () => {
    const error = await failureFromResponse(reply(401, 'Invalid credentials\n'));
    expect(error.message).toBe('Invalid credentials');
    expect(error.code).toBe('unauthenticated');
  });

  it('does not show an HTML page as a message, and takes the request id from the header', async () => {
    const error = await failureFromResponse(
      reply(500, '<html>oops</html>', { 'X-Request-ID': 'req-3' }),
    );
    expect(error.message).not.toContain('<html>');
    expect(error.requestId).toBe('req-3');
  });

  it('reports a forbidden answer as permission_denied, JSON or not', async () => {
    expect((await failureFromResponse(reply(403, 'CSRF token invalid'))).code).toBe(
      'permission_denied',
    );
    expect(
      (
        await failureFromResponse(
          reply(403, JSON.stringify({ code: 'permission_denied', message: 'No.' })),
        )
      ).code,
    ).toBe('permission_denied');
  });
});

describe('throwIfFailed and toActionError', () => {
  it('throws an ApiFailure whose error survives toActionError', async () => {
    const thrown = await throwIfFailed(
      reply(409, JSON.stringify({ code: 'conflict', message: 'Busy.' })),
    ).catch((e: unknown) => e);
    expect(thrown).toBeInstanceOf(ApiFailure);
    expect(toActionError(thrown)).toMatchObject({ code: 'conflict', message: 'Busy.' });
  });

  it('keeps a client failure message instead of the generic one', () => {
    expect(
      toActionError(
        clientFailure('precondition', 'This browser cannot use a passkey.', 'Use another.'),
      ),
    ).toEqual({
      code: 'precondition',
      message: 'This browser cannot use a passkey.',
      hint: 'Use another.',
    });
  });

  it('turns a network TypeError into a reachable-server message with a hint', () => {
    const error = toActionError(new TypeError('Failed to fetch'));
    expect(error.code).toBe('network');
    expect(error.hint).toBeTruthy();
  });
});
