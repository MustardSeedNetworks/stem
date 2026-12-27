import { afterEach, describe, expect, it } from 'vitest';
import i18n from '../i18n';
import {
  ApiFailure,
  clientFailure,
  failureFromResponse,
  inPageLanguage,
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

  it('reads the 422 precondition of the licence gate', async () => {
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

describe('the language of a refusal', () => {
  afterEach(() => i18n.changeLanguage('en'));

  const refused = (text: unknown): Response =>
    reply(
      404,
      JSON.stringify({
        code: 'interface_not_found',
        message: 'Interface eth9 does not exist on this host.',
        hint: 'Choose another one.',
        text,
      }),
    );

  it('words one it knows in the language of the page, with its values', async () => {
    await i18n.changeLanguage('es');
    const error = await failureFromResponse(
      refused({ code: 'interface_missing', values: { interface: 'eth9<b>' } }),
    );
    expect(error.message).toBe('La interfaz eth9<b> no existe en este equipo.');
    expect(error.hint).toMatch(/^Elija una interfaz de la lista actual/);
    expect(error.code).toBe('interface_not_found');
  });

  it('words the findings behind it too, and keeps the words of one it does not know', async () => {
    const body = JSON.stringify({
      code: 'invalid_input',
      message: 'The report cannot print every character in the Customer field.',
      text: { code: 'report_customer' },
      details: [
        {
          reason: '顧 客 cannot be printed in a report.',
          text: { code: 'report_characters', values: { characters: '顧 客' } },
        },
        { field: 'site', reason: 'A newer reason.', text: { code: 'from_a_newer_stem' } },
        { reason: 'A reason without a code.' },
      ],
    });
    const rest = [
      expect.objectContaining({ field: 'site', reason: 'A newer reason.' }),
      expect.objectContaining({ reason: 'A reason without a code.' }),
    ];
    await i18n.changeLanguage('es');
    const error = await failureFromResponse(reply(400, body));
    expect(error.message).toContain('«Cliente»');
    expect(error.details).toEqual([
      expect.objectContaining({ reason: 'No se puede imprimir «顧 客» en un informe.' }),
      ...rest,
    ]);
    expect(inPageLanguage(error, 'en').details).toEqual([
      expect.objectContaining({ reason: '顧 客 cannot be printed in a report.' }),
      ...rest,
    ]);
  });

  it.each([
    [
      'launchctl',
      'com.stem.update',
      'sudo launchctl enable system/com.stem.update && sudo launchctl bootstrap system /Library/LaunchDaemons/com.stem.update.plist',
      'sudo log show --predicate \'process == "stem"\' --last 1h',
    ],
    [
      'schtasks',
      'Stem Update',
      'schtasks /Run /TN "Stem Update"',
      'schtasks /Query /TN "Stem Update" /V /FO LIST',
    ],
  ])('shows the commands of %s as they are to be typed', async (_name, name, fix, log) => {
    await i18n.changeLanguage('es');
    const error = await failureFromResponse(
      refused({ code: 'updater_failed', values: { name, fix, log } }),
    );
    expect(error.message).toContain(`(${name})`);
    expect(error.hint).toContain(`\`${log}\``);
    expect(error.hint).toContain(`\`${fix}\``);
  });

  it.each([
    ['without a code', undefined],
    ['with a code of a newer Stem', { code: 'from_a_newer_stem' }],
  ])("keeps the daemon's words for one %s", async (_name, text) => {
    await i18n.changeLanguage('es');
    const error = await failureFromResponse(refused(text));
    expect(error.message).toBe('Interface eth9 does not exist on this host.');
    expect(error.hint).toBe('Choose another one.');
  });
});
