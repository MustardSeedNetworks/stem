import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';

/** Says that the port has no link, and for how much longer Stem waits for it. */
export function NoLinkNote({ seconds }: { seconds: number | undefined }): ReactElement | null {
  const { t } = useTranslation('common');
  if (!seconds) {
    return null;
  }
  return (
    <p className="text-xs text-text-muted" data-testid="no-link">
      {t('progress.noLink', { seconds })}
    </p>
  );
}
