/**
 * One failure shape for every request the interface makes.
 *
 * The daemon answers a failure with `{code, message, hint, field?, requestId,
 * retryAfter?}` (roots ADR 0006), and roots' auth-ui turns that into
 * an `ApiError`. A failed response is read here rather than passed to auth-ui
 * directly so that a plain-text body (a proxy, or anything else in front of
 * the daemon) becomes the message instead of "The server answered 502 without
 * details".
 *
 * `ApiFailure` is how a helper throws an `ApiError`: `toApiError` would reduce a
 * plain `Error` to "Something went wrong in the interface", which is the
 * generic message this file exists to get rid of. Pass what was thrown to
 * `toActionError`, not to `toApiError`.
 */
import {
  type ApiError,
  type ApiErrorCode,
  apiErrorFromBody,
  toApiError,
} from '@mustardseednetworks/auth-ui/errors';
import i18n from '../i18n';
import { logWarn } from '../utils/logger';
import { codeText } from './failureText';

export type { ApiError, ApiErrorCode };

/** Longest plain-text body worth showing as a message; more is a page, not a sentence. */
const MAX_TEXT_MESSAGE = 300;

export class ApiFailure extends Error {
  readonly error: ApiError;

  constructor(error: ApiError) {
    super(error.message);
    this.name = 'ApiFailure';
    this.error = error;
  }
}

/** An `ApiFailure` for a failure that never reached the daemon, or that the client itself decided. */
export function clientFailure(code: ApiErrorCode, message: string, hint?: string): ApiFailure {
  return new ApiFailure(hint === undefined ? { code, message } : { code, message, hint });
}

/** What `useActionError` and every catch block pass a thrown value through. */
export function toActionError(thrown: unknown): ApiError {
  return thrown instanceof ApiFailure ? thrown.error : toApiError(thrown);
}

/** The deadline firing is not a transport failure: the server was reachable and did not answer. */
export function deadlineFailure(): ApiFailure {
  return clientFailure(
    'unreachable',
    i18n.t('errors:client.timeout.message'),
    i18n.t('errors:client.timeout.hint'),
  );
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function parseJsonObject(text: string): Record<string, unknown> | undefined {
  if (!text.trimStart().startsWith('{')) {
    return undefined;
  }
  try {
    const parsed: unknown = JSON.parse(text);
    return isRecord(parsed) ? parsed : undefined;
  } catch (error) {
    logWarn('A failure body that looked like JSON did not parse', {
      component: 'apiError',
      additionalData: { error: error instanceof Error ? error.message : 'parse failed' },
    });
    return undefined;
  }
}

/**
 * A refusal and its findings in the page's language. One without a text code, or with
 * a code this page does not know, keeps the daemon's own words. A component passes the
 * language it renders in, or the React compiler reuses the words of the last one.
 */
export function inPageLanguage<E extends Pick<ApiError, 'message' | 'hint' | 'text' | 'details'>>(
  error: E,
  language: string = i18n.language,
): E {
  const known = error.text && codeText(error.text.code, error.text.values, language);
  const details = error.details?.map((detail) => ({
    ...detail,
    reason:
      (detail.text && codeText(detail.text.code, detail.text.values, language)?.message) ??
      detail.reason,
  }));
  return { ...error, ...known, ...(details && { details }) };
}

/** Reads a failed response into an `ApiError` in the page's language. Consumes the body. */
export async function failureFromResponse(response: Response): Promise<ApiError> {
  let text = '';
  try {
    text = await response.text();
  } catch (error) {
    logWarn('A failure response body could not be read', {
      component: 'apiError',
      additionalData: {
        status: response.status,
        error: error instanceof Error ? error.message : 'read failed',
      },
    });
  }
  const body = parseJsonObject(text);
  if (body !== undefined) {
    return inPageLanguage(
      apiErrorFromBody(response.status, body, response.headers, response.statusText),
    );
  }
  const plain = text.trim();
  const usable = plain !== '' && plain.length <= MAX_TEXT_MESSAGE && !plain.startsWith('<');
  return apiErrorFromBody(
    response.status,
    usable ? { message: plain } : undefined,
    response.headers,
    response.statusText,
  );
}

/** Throws the failure of a non-2xx response; returns the response otherwise. */
export async function throwIfFailed(response: Response): Promise<Response> {
  if (!response.ok) {
    throw new ApiFailure(await failureFromResponse(response));
  }
  return response;
}
