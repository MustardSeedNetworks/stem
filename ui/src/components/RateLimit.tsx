/** What the chosen link carries, under the field that sets a rate. */
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { shownMbps } from '../lib/linkLimits';

export function RateLimit({ mbps }: { mbps: number | undefined }): ReactElement | null {
  const { t } = useTranslation('settings');
  return mbps === undefined ? null : (
    <p className="text-xs text-text-muted" data-testid="rate-limit">
      {t('linkSpeed.atMost', { mbps: shownMbps(mbps) })}
    </p>
  );
}
