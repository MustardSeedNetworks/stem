/** What became of the VLAN tag on a test's frames. */
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import type { Tag, TagResult } from '../types/generated/test-result';

export function TagNote({ tag }: { tag: TagResult | undefined }): ReactElement | null {
  const { t } = useTranslation('common');
  if (!tag) return null;
  const name = ({ id, priority, service }: Tag): string =>
    service
      ? t('vlan.result.serviceTag', { id, priority })
      : t('vlan.result.tag', { id, priority });
  const { compared, changed, cameBack, cameBackInner } = tag;
  const sent = name(tag.sent);

  let text = t('vlan.result.kept', { sent, compared });
  if (compared === 0) text = t('vlan.result.silent', { sent });
  else if (changed > 0) {
    const back = cameBack ? name(cameBack) : '';
    text = cameBack
      ? t('vlan.result.changed', {
          sent,
          changed,
          compared,
          back: cameBackInner
            ? t('vlan.result.two', { outer: back, inner: name(cameBackInner) })
            : back,
        })
      : t('vlan.result.removed', { sent, changed, compared });
  }
  const failed = tag.limit.state === 'notMet';
  return (
    <p
      className={`mt-1 text-sm ${failed ? 'text-status-error-strong' : 'text-text-muted'}`}
      data-testid="vlan-result"
    >
      {text}
      {tag.limit.reason === 'farEndUnknown' ? ` ${t('vlan.result.farEndUnknown')}` : ''}
    </p>
  );
}
