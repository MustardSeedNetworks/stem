/**
 * The packet path the running reflector reached and, when it fell back from
 * XDP, why (ADR-0014 §4). Shown on the Reflector page and under the
 * reflector's interface in Settings > Interfaces.
 */

import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import type { TFunction } from 'i18next';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import type { PacketPath } from '../types/api';

interface PacketPathLineProps {
  path: PacketPath;
}

function pathLabel(path: PacketPath, t: TFunction<'common'>): string {
  if (path.path !== 'xdp') {
    return t(`reflector.packetPath.path.${path.path}`);
  }
  const attach = t(`reflector.packetPath.attach.${path.xdpAttach ?? 'generic'}`);
  // An in-kernel reply binds no AF_XDP socket, so zero-copy or copy does not apply.
  let mode = path.zeroCopy ? t('reflector.packetPath.zeroCopy') : t('reflector.packetPath.copy');
  if (path.inKernelReflect) {
    mode = t('reflector.packetPath.inKernel');
  }
  return `${t('reflector.packetPath.path.xdp')} (${attach}, ${mode})`;
}

export function PacketPathLine({ path }: PacketPathLineProps): ReactElement {
  const { t } = useTranslation('common');
  return (
    <div className="flex flex-col gap-tight text-sm" data-testid="packet-path">
      <span className="flex items-center gap-default">
        <span className="text-text-muted">{t('reflector.packetPath.label')}</span>
        <StatusPill tone={path.path === 'xdp' ? 'success' : 'warning'} label={pathLabel(path, t)} />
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
