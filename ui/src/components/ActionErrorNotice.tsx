/**
 * ActionErrorNotice — the shared ActionError with this product's translated
 * labels. Every failed primary action renders one of these beside the action.
 * It takes its own full-width row: it wraps long messages and ids, so it must
 * not sit in a fixed-width flex cell.
 */

import { ActionError, type ActionErrorValue } from '@mustardseednetworks/ui-shared/ActionError';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';

interface ActionErrorNoticeProps {
  error: ActionErrorValue | null;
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
  const { t } = useTranslation('common');
  if (error === null) {
    return null;
  }
  const notice = (
    <ActionError
      error={error}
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
