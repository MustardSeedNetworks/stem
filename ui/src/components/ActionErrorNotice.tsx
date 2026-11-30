/**
 * ActionErrorNotice — the shared ActionError with this product's translated
 * labels. Every failed primary action renders one of these beside the action.
 * It takes its own full-width row: it wraps long messages and ids, so it must
 * not sit in a fixed-width flex cell.
 */
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { ActionError, type ActionErrorValue } from '../shared/ActionError';

interface ActionErrorNoticeProps {
  error: ActionErrorValue | null;
  className?: string;
  'data-testid'?: string;
}

export function ActionErrorNotice({
  error,
  className,
  'data-testid': testId,
}: ActionErrorNoticeProps): ReactElement | null {
  const { t } = useTranslation('common');
  if (error === null) {
    return null;
  }
  return (
    <ActionError
      error={error}
      hintLabel={t('actionError.nextStep')}
      requestIdLabel={t('actionError.requestId')}
      copyLabel={t('actionError.copy')}
      copiedLabel={t('actionError.copied')}
      {...(className === undefined ? {} : { className })}
      {...(testId === undefined ? {} : { 'data-testid': testId })}
    />
  );
}
