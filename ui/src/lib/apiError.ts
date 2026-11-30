/**
 * One failure shape for every request the interface makes.
 *
 * The daemon answers a failure with `{code, message, hint, field?, requestId,
 * retryAfter?}` (foundation ADR 0006), and foundation's auth-ui turns that into
 * an `ApiError`. This daemon has not finished moving to that body, so a failed
 * response is read here rather than passed to auth-ui directly:
 *
 * - the older envelope `{error, code, message}` is handled by auth-ui itself;
 * - a plain-text body (sign-in, MFA and the CSRF middleware wrote them) becomes
 *   the message, so the sentence the operator used to see is not replaced by
 *   "The server answered 401 without details";
 * - the 402 feature gate is mapped by `legacyFeatureGate` below.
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

function stringField(body: Record<string, unknown>, key: string): string | undefined {
  const value = body[key];
  return typeof value === 'string' && value !== '' ? value : undefined;
}

/**
 * The 402 an unlicensed daemon answers a gated action with:
 * `{error, code: "TIER_TOO_LOW", requiredFeature, upgradeMessage}`. The message
 * names the feature and the tier from the translation catalog (the daemon's
 * `error` is the fixed sentence "Feature requires a higher tier"); the hint is
 * the daemon's own upgrade instruction. D-STEM-82 answers 422 with a
 * precondition body that carries both, and this goes with it.
 */
function legacyFeatureGate(status: number, body: Record<string, unknown>): ApiError | undefined {
  if (status !== 402 || body.code !== 'TIER_TOO_LOW') {
    return undefined;
  }
  const hint = stringField(body, 'upgradeMessage');
  return {
    code: 'precondition',
    message: i18n.t('errors:test.featureGate', { feature: stringField(body, 'requiredFeature') }),
    status,
    ...(hint === undefined ? {} : { hint }),
  };
}

/** Reads a failed response into an `ApiError`. Consumes the body. */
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
    return (
      legacyFeatureGate(response.status, body) ??
      apiErrorFromBody(response.status, body, response.headers, response.statusText)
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
