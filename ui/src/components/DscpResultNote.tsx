/** What became of the DSCP value on a test's frames. */
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import type { DSCPResult } from '../types/generated/test-result';

export function DscpResultNote({ dscp }: { dscp: DSCPResult | undefined }): ReactElement | null {
  const { t } = useTranslation('common');
  if (!dscp) return null;
  const { sent, compared, changed, cameBack = [] } = dscp;

  const figures = {
    sent,
    changed,
    compared,
    back: cameBack[0]?.value,
    frames: cameBack[0]?.frames,
  };
  let text = t('dscp.result.kept', figures);
  if (compared === 0) text = t('dscp.result.silent', figures);
  else if (cameBack.length > 1) text = t('dscp.result.mixed', figures);
  else if (changed > 0) text = t('dscp.result.changed', figures);
  const failed = dscp.limit.state === 'notMet';
  return (
    <p
      className={`mt-1 text-sm ${failed ? 'text-status-error-strong' : 'text-text-muted'}`}
      data-testid="dscp-result"
    >
      {text}
      {changed > 0 ? ` ${t('dscp.result.direction')}` : ''}
      {dscp.limit.reason === 'farEndUnknown' ? ` ${t('dscp.result.farEndUnknown')}` : ''}
    </p>
  );
}
