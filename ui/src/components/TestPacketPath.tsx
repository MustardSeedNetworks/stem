/** Which packet path a test took, and the note for a run whose tests took different ones. */
import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { packetPathText } from '../lib/packetPathText';
import type { PacketPath } from '../types/api';

interface TestPacketPathProps {
  path: PacketPath | undefined;
  /** The run's tests took different paths, so why this one is not XDP matters. */
  differs: boolean | undefined;
}

export function TestPacketPath({ path, differs }: TestPacketPathProps): ReactElement | null {
  const { t } = useTranslation('common');
  if (!path) return null;
  return (
    <p className="mt-1 text-sm text-text-muted" data-testid="test-packet-path">
      {t('results.packetPath', { path: packetPathText(t, path) })}
      {differs && path.fallbackReason ? (
        <span title={path.detail}>
          {'. '}
          {t(`reflector.packetPath.reason.${path.fallbackReason}`)}
        </span>
      ) : null}
    </p>
  );
}

export function PathsDifferNote({ differ }: { differ: boolean | undefined }): ReactElement | null {
  const { t } = useTranslation('common');
  if (!differ) return null;
  return (
    <Alert tone="warning" className="mt-3" data-testid="paths-differ">
      {t('results.pathsDiffer')}
    </Alert>
  );
}
