/**
 * stem's toast queue: the shared provider (ui-shared Toast) with its live
 * region and dismiss buttons named in the operator's language. Raise a toast
 * with `useToast().addToast({ message, type })` from ui-shared/toastContext.
 */
import { ToastProvider as SharedToastProvider } from '@mustardseednetworks/ui-shared/Toast';
import type { ReactElement, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

export function ToastProvider({ children }: { children: ReactNode }): ReactElement {
  const { t } = useTranslation('common');
  return (
    <SharedToastProvider
      labels={{
        region: t('accessibility.notifications'),
        dismiss: t('accessibility.dismissAlert'),
      }}
    >
      {children}
    </SharedToastProvider>
  );
}
