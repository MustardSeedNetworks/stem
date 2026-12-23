/** How fast a link is, who says so, and what makes it carry less. */
import type { TFunction } from 'i18next';
import type { Speed } from '../types/generated/interface-info';

export function linkSpeedText(t: TFunction<'common'>, speed: Speed): string {
  const why = [
    speed.limit ? t(`link.limit.${speed.limit}`) : '',
    speed.tagBytes ? t('link.tag', { bytes: speed.tagBytes }) : '',
  ].filter(Boolean);
  const port = speed.portMbps ? `; ${t('link.port', { mbps: speed.portMbps })}` : '';
  const said = t(`link.speed.${speed.source}`, { mbps: speed.mbps }) + port;
  return why.length === 0 ? said : `${said}. ${why.join(' ')}`;
}
