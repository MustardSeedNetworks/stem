import i18n from '../i18n';
import type {
  FailuresTranslations,
  ReasonsTranslations,
  RefusalsTranslations,
} from '../i18n/types';
import type { Failure, RunPlanStep, Why } from '../types/generated/test-result';

/** What an operator is told about a failure. */
export interface FailureText {
  message?: string | undefined;
  hint?: string | undefined;
}

function isKnown(code: string): code is keyof FailuresTranslations {
  return i18n.exists(`failures:${code}.message`);
}

function isRefusal(code: string): code is keyof RefusalsTranslations {
  return i18n.exists(`refusals:${code}.message`);
}

/** What a failure or a refusal says in `language`, undefined for one this page does not know. */
export function codeText(
  code: string,
  values: Record<string, unknown> = {},
  language: string = i18n.language,
): { message: string; hint: string } | undefined {
  if (isKnown(code)) {
    const t = i18n.getFixedT(language, 'failures');
    return { message: t(`${code}.message`, values), hint: t(`${code}.hint`, values) };
  }
  if (isRefusal(code)) {
    const t = i18n.getFixedT(language, 'refusals');
    return { message: t(`${code}.message`, values), hint: t(`${code}.hint`, values) };
  }
  return undefined;
}

function isReason(code: string): code is keyof ReasonsTranslations {
  return i18n.exists(`reasons:${code}`);
}

/** A judgement in the page's language, undefined for one this page does not know. */
function reasonText({ code, values, frameSize, mix }: Why): string | undefined {
  if (!isReason(code)) {
    return undefined;
  }
  const reason = i18n.t(`reasons:${code}`, values ?? {});
  if (mix) {
    return i18n.t('reasons:at_mix', { mix, reason });
  }
  return frameSize ? i18n.t('reasons:at_frame_size', { frameSize, reason }) : reason;
}

/** Why a step gave no pass. Its own hint comes with a cause that no size measured. */
export function whyOf(step: RunPlanStep): Why | undefined {
  return step.hint ? undefined : step.result?.why;
}

/**
 * The text of a failure, or of the judgement `why`, in the page's language. One
 * without a code, or with a code this page does not know, keeps the daemon's own
 * words. A component that shows it has to use `useTranslation`, which draws it
 * again in a new language.
 */
export function failureText(
  failure: Failure | undefined,
  recorded: FailureText,
  why?: Why,
): FailureText {
  const known = failure && codeText(failure.code, failure.values);
  if (known) {
    return known;
  }
  return { message: (why && reasonText(why)) ?? recorded.message, hint: recorded.hint };
}
