/**
 * ActionErrorNotice — the shared ActionError with this product's translated
 * labels. Every failed primary action renders one of these beside the action.
 * A refusal the page knows is worded here, so it follows a change of language.
 * It takes its own full-width row: it wraps long messages and ids, so it must
 * not sit in a fixed-width flex cell.
 */

import { ActionError, type ActionErrorValue } from '@mustardseednetworks/ui-shared/ActionError';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, inPageLanguage } from '../lib/apiError';

interface ActionErrorNoticeProps {
  error: (ActionErrorValue & Pick<ApiError, 'text' | 'details'>) | null;
  className?: string;
  /** Test id of an element around the error, for a page that has to find this action's error. */
  wrapperTestId?: string;
  'data-testid'?: string;
}

export function ActionErrorNotice({
  error,
  className,
  wrapperTestId,
  'data-testid': testId,
}: ActionErrorNoticeProps): ReactElement | null {
  const { t, i18n } = useTranslation('common');
  if (error === null) {
    return null;
  }
  const notice = (
    <ActionError
      error={inPageLanguage(error, i18n.language)}
      hintLabel={t('actionError.nextStep')}
      requestIdLabel={t('actionError.requestId')}
      copyLabel={t('actionError.copy')}
      copiedLabel={t('actionError.copied')}
      copyFailedLabel={t('actionError.copyFailed')}
      {...(className === undefined ? {} : { className })}
      {...(testId === undefined ? {} : { 'data-testid': testId })}
    />
  );
  return wrapperTestId === undefined ? notice : <div data-testid={wrapperTestId}>{notice}</div>;
}
