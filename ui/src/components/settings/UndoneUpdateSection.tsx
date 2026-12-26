/**
 * The newer release whose update failed here and was undone: why, when
 * automatic updates try it again, and the last lines it logged. The daemon
 * gives those lines to a signed-in browser only, never to an API token.
 */

import {
  type UndoneUpdateCause,
  type UndoneUpdateMode,
  UndoneUpdateNotice,
} from '@mustardseednetworks/ui-shared/UndoneUpdateNotice';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import type { ReactElement, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { failureFromResponse, toActionError } from '../../lib/apiError';
import { formatRoom } from '../../lib/formatRoom';
import { authFetch } from '../../stores/auth-store';
import type { UndoneUpdate } from '../../types/generated/update-state';
import type { UpdateUndoneLog } from '../../types/generated/update-undone-log';

export const UPDATE_UNDONE_LOG_ENDPOINT = '/api/v1/update/undone/log';

async function loadLog(): Promise<readonly string[]> {
  const response = await authFetch(UPDATE_UNDONE_LOG_ENDPOINT);
  if (!response.ok) {
    throw await failureFromResponse(response);
  }
  return ((await response.json()) as UpdateUndoneLog).lines;
}

interface UndoneUpdateSectionProps {
  undone: UndoneUpdate;
  mode: UndoneUpdateMode;
}

export function UndoneUpdateSection({ undone, mode }: UndoneUpdateSectionProps): ReactElement {
  const { t } = useTranslation('settings');
  const locale = useLocale();
  const { version } = undone;
  const time = new Date(undone.at).toLocaleString(locale);
  const until = undone.until ? new Date(undone.until).toLocaleString(locale) : '';
  const causes: Record<UndoneUpdateCause, string> = {
    start_limit: t('update.undone.cause.start_limit', { version }),
    start_silent: t('update.undone.cause.start_silent', { version }),
    cut_short: t('update.undone.cause.cut_short', { version }),
    no_room: t('update.undone.cause.no_room', { version }),
    failed: t('update.undone.cause.failed', { version }),
  };
  return (
    <UndoneUpdateNotice
      undone={undone}
      mode={mode}
      labels={{
        title: t('update.undone.title', { version, time }),
        causes,
        waitsForNewer: t('update.undone.waitsForNewer', { version }),
        waitsForRoom: t('update.undone.waitsForRoom', {
          version,
          size: formatRoom(undone.room ?? 0, locale),
        }),
        waitsUntil: t('update.undone.waitsUntil', { version, until }),
        triedAgain: t('update.undone.triedAgain', { version }),
        onRequestOnly: t('update.undone.onRequestOnly', { version }),
        log: t('update.undone.log', { version }),
      }}
      loadLog={loadLog}
      renderLogError={(error): ReactNode => (
        <p data-testid="undone-update-log-error">
          {t('update.undone.logFailed', { reason: toActionError(error).message })}
        </p>
      )}
    />
  );
}
