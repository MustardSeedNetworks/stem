/**
 * stem's render-error boundaries, for the app and for one page: the shared
 * class (ui-shared ErrorBoundary) with stem's labels and logger. A boundary has
 * to be a class and cannot call useTranslation, so these wrappers do it for it.
 */
import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import {
  type ErrorFallbackProps,
  ErrorBoundary as SharedErrorBoundary,
} from '@mustardseednetworks/ui-shared/ErrorBoundary';
import { PageLoadError } from '@mustardseednetworks/ui-shared/lazyPage';
import type { ErrorInfo, ReactElement, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { logError } from '../utils/logger';

function logRenderError(error: Error, info: ErrorInfo): void {
  logError(error, {
    component: 'ErrorBoundary',
    action: 'componentDidCatch',
    additionalData: { componentStack: info.componentStack },
  });
}

/** The whole app, outside the router and the providers. */
export function ErrorBoundary({ children }: { children: ReactNode }): ReactElement {
  const { t } = useTranslation('common');
  return (
    <SharedErrorBoundary
      labels={{
        title: t('errorBoundary.title'),
        description: t('errorBoundary.defaultMessage'),
        reload: t('errorBoundary.reload'),
      }}
      onError={logRenderError}
      // The message can name internals, so only a development build shows it.
      showDetails={import.meta.env.DEV}
    >
      {children}
    </SharedErrorBoundary>
  );
}

/**
 * A page whose code will not load is a tab from before an update, not a page
 * bug: retrying in place cannot help, reloading does.
 */
function UpdatedNotice({ reload }: { reload: () => void }) {
  const { t } = useTranslation('common');
  return (
    <Alert
      tone="error"
      title={t('errorBoundary.updatedTitle')}
      data-testid="page-load-error"
      action={
        <Button size="sm" onClick={reload} data-testid="page-load-reload">
          {t('errorBoundary.reload')}
        </Button>
      }
    >
      {t('errorBoundary.updatedDescription')}
    </Alert>
  );
}

function updatedFallback({ error, reload }: ErrorFallbackProps): ReactNode {
  return error instanceof PageLoadError ? <UpdatedNotice reload={reload} /> : null;
}

/** One page: the rail and header stay up. The caller keys it by path. */
export function PageErrorBoundary({ children }: { children: ReactNode }): ReactElement {
  const { t } = useTranslation('common');
  return (
    <SharedErrorBoundary
      variant="page"
      labels={{
        title: t('errorBoundary.pageTitle'),
        description: t('errorBoundary.pageDescription'),
        reload: t('errorBoundary.reload'),
        retry: t('errorBoundary.retry'),
      }}
      onError={logRenderError}
      fallback={updatedFallback}
      showDetails={import.meta.env.DEV}
    >
      {children}
    </SharedErrorBoundary>
  );
}
