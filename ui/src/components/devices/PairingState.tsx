/** Whether a device is paired, and the certificate its reflector must show. */
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import type { Device } from '../../lib/devices';

export function PairingState({ pairing }: Pick<Device, 'pairing'>): ReactElement {
  const { t } = useTranslation('common');
  if (!pairing) return <StatusPill tone="unknown" label={t('paired.no')} />;
  if (pairing.damaged) {
    return (
      <div className="flex flex-wrap items-center gap-2">
        <StatusPill tone="error" label={t('paired.damaged')} />
        <span className="text-sm text-text-secondary">{t('paired.damagedHint')}</span>
      </div>
    );
  }
  return (
    <div className="flex flex-wrap items-center gap-2">
      <StatusPill tone="success" label={t('paired.yes')} />
      <span className="text-sm text-text-muted">{t('pairing.fingerprint')}</span>
      <span className="break-all font-mono text-xs">{pairing.fingerprint}</span>
    </div>
  );
}
