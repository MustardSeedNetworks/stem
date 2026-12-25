import i18n from '../i18n';
import type { FailuresTranslations } from '../i18n/types';
import type { Failure } from '../types/generated/test-result';

/** What an operator is told about a failure. */
export interface FailureText {
  message?: string | undefined;
  hint?: string | undefined;
}

function isKnown(code: string): code is keyof FailuresTranslations {
  return i18n.exists(`failures:${code}.message`);
}

/**
 * The text of a failure in the page's language. One without a code, or with a
 * code this page does not know, keeps the daemon's own words. A component that
 * shows it has to use `useTranslation`, which draws it again in a new language.
 */
export function failureText(failure: Failure | undefined, recorded: FailureText): FailureText {
  const code = failure?.code;
  if (!code || !isKnown(code)) {
    return recorded;
  }
  const values = failure.values ?? {};
  return {
    message: i18n.t(`failures:${code}.message`, values),
    hint: i18n.t(`failures:${code}.hint`, values),
  };
}
