/**
 * The packet path the running reflector reached and, when it fell back from
 * XDP, why (ADR-0014 §4). Shown on the Reflector page and under the
 * reflector's interface in Settings > Interfaces.
 */

import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { packetPathText } from '../lib/packetPathText';
import type { PacketPath } from '../types/api';

interface PacketPathLineProps {
  path: PacketPath;
}

export function PacketPathLine({ path }: PacketPathLineProps): ReactElement {
  const { t } = useTranslation('common');
  return (
    <div className="flex flex-col gap-tight text-sm" data-testid="packet-path">
      <span className="flex items-center gap-default">
        <span className="text-text-muted">{t('reflector.packetPath.label')}</span>
        <StatusPill
          tone={path.path === 'xdp' ? 'success' : 'warning'}
          label={packetPathText(t, path)}
        />
      </span>
      {path.fallbackReason ? (
        <span
          className="text-text-secondary"
          title={path.detail}
          data-testid="packet-path-reason"
          data-reason={path.fallbackReason}
        >
          {t(`reflector.packetPath.reason.${path.fallbackReason}`)}
        </span>
      ) : null}
      {path.notPromiscuous ? (
        <span className="text-text-secondary" data-testid="packet-path-not-promiscuous">
          {t('reflector.packetPath.notPromiscuous')}
        </span>
      ) : null}
      {path.otherAddress ? (
        <span className="text-text-secondary" data-testid="packet-path-other-address">
          {t('reflector.packetPath.otherAddress', { address: path.otherAddress })}
        </span>
      ) : null}
      {path.path !== 'none' && !path.realtime ? (
        <span className="text-text-secondary" data-testid="packet-path-normal-priority">
          {t('reflector.packetPath.normalPriority')}
        </span>
      ) : null}
    </div>
  );
}
