import { documentTitle } from '@mustardseednetworks/ui-shared/documentTitle';
import { NotFound } from '@mustardseednetworks/ui-shared/NotFound';
import { type ReactElement, useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { RoutedPageHeader } from './RoutedPageHeader';

/**
 * Shown for any path no page owns, in place of a silent redirect that left
 * the operator on a page they never asked for with no hint the address was wrong.
 */
export function NotFoundPanel(): ReactElement {
  const { t } = useTranslation('common');
  const product = t('app.title');
  const title = t('notFound.title');

  useEffect(() => {
    document.title = documentTitle(title, product);
  }, [title, product]);

  return (
    <NotFound
      header={<RoutedPageHeader kicker={t('notFound.kicker')} title={title} />}
      title={t('notFound.body', { product })}
      hint={t('notFound.hint')}
      action={
        <Link
          to="/"
          data-testid="not-found-home"
          className="inline-flex min-h-11 items-center text-brand-primary hover:underline"
        >
          {t('notFound.home', { product })}
        </Link>
      }
    />
  );
}
