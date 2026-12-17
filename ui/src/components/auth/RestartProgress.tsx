/**
 * The whole screen while Stem restarts: what is happening, then sign-in once
 * /__version answers with a different startedAt (auth-ui waitForRestart).
 * Waiting has an end: after two minutes it says what to check, and can keep
 * waiting.
 */
import { waitForRestart } from '@mustardseednetworks/auth-ui/restart';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { type ReactElement, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { probeVersion } from '../../lib/restart';
import { ActionErrorNotice } from '../ActionErrorNotice';

/** After this long without the restarted daemon, the operator is told what to check. */
const GIVE_UP_AFTER_MS = 120_000;

interface RestartProgressProps {
  /** startedAt of the daemon that was asked to restart. */
  since: string;
  /** The restarted daemon answers. */
  onBack: () => void;
}

export function RestartProgress({ since, onBack }: RestartProgressProps): ReactElement {
  const { t } = useTranslation('settings');
  const [gaveUp, setGaveUp] = useState(false);

  useEffect(() => {
    if (gaveUp) return;
    const controller = new AbortController();
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      controller.abort();
    }, GIVE_UP_AFTER_MS);
    waitForRestart({ since, probe: probeVersion, signal: controller.signal }).then(onBack, () => {
      if (timedOut) setGaveUp(true);
    });
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [since, onBack, gaveUp]);

  return (
    <main
      className="fixed inset-0 z-50 grid place-items-center bg-surface-base px-4 text-text-primary"
      data-testid="restart-progress"
    >
      <div className="w-full max-w-md stack">
        {gaveUp ? (
          <>
            <ActionErrorNotice
              error={{
                code: 'unavailable',
                message: t('daemon.restartSlow'),
                hint: t('daemon.restartSlowHint'),
              }}
              wrapperTestId="restart-progress-slow"
            />
            <Button onClick={() => setGaveUp(false)} data-testid="restart-progress-keep-waiting">
              {t('daemon.keepWaiting')}
            </Button>
          </>
        ) : (
          <>
            <p
              role="status"
              className="text-lg font-semibold"
              data-testid="restart-progress-status"
            >
              {t('daemon.restarting')}
            </p>
            <p className="text-sm text-text-muted">{t('daemon.restartingDetail')}</p>
          </>
        )}
      </div>
    </main>
  );
}
