import i18n from '../i18n';
import type { FailuresTranslations, ReasonsTranslations } from '../i18n/types';
import type { Failure, RunPlanStep, Why } from '../types/generated/test-result';

/** What an operator is told about a failure. */
export interface FailureText {
  message?: string | undefined;
  hint?: string | undefined;
}

function isKnown(code: string): code is keyof FailuresTranslations {
  return i18n.exists(`failures:${code}.message`);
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
  const code = failure?.code;
  if (!code || !isKnown(code)) {
    const message = (why && reasonText(why)) ?? recorded.message;
    return { message, hint: recorded.hint };
  }
  const values = failure.values ?? {};
  return {
    message: i18n.t(`failures:${code}.message`, values),
    hint: i18n.t(`failures:${code}.hint`, values),
  };
}
