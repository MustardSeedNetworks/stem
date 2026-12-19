/**
 * stem's app-level render-error boundary: the shared class (ui-shared
 * ErrorBoundary) with stem's labels and logger. A boundary has to be a class
 * and cannot call useTranslation, so this wrapper does it for it.
 */
import { ErrorBoundary as SharedErrorBoundary } from '@mustardseednetworks/ui-shared/ErrorBoundary';
import type { ReactElement, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { logError } from '../utils/logger';

export function ErrorBoundary({ children }: { children: ReactNode }): ReactElement {
  const { t } = useTranslation('common');
  return (
    <SharedErrorBoundary
      labels={{
        title: t('errorBoundary.title'),
        description: t('errorBoundary.defaultMessage'),
        reload: t('errorBoundary.reload'),
      }}
      onError={(error, info) =>
        logError(error, {
          component: 'ErrorBoundary',
          action: 'componentDidCatch',
          additionalData: { componentStack: info.componentStack },
        })
      }
      // The message can name internals, so only a development build shows it.
      showDetails={import.meta.env.DEV}
    >
      {children}
    </SharedErrorBoundary>
  );
}
