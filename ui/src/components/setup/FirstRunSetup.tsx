/**
 * First-run setup: the shared wizard (auth-ui `setup`) in Stem's frame. The
 * account and the update choice claim the install; signed in, the operator
 * can add a second factor, approves the interface Stem tests on and chooses
 * this Stem's role. AuthGate keeps it
 * mounted until it reports done, so the claim's new session does not end it.
 */

import { takeSetupCode } from '@mustardseednetworks/auth-ui/firstrun';
import { type SetupClaimOutcome, SetupWizard } from '@mustardseednetworks/auth-ui/setup';
import { Activity } from 'lucide-react';
import { type ReactElement, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import type { PerformLoginResult } from '../../stores/auth-store';
import { RoleStep } from './RoleStep';
import { createSetupAdapter } from './setupAdapter';

// The first-run link (`stem setup link`, /setup#code=...) carries the setup
// code. It is read once, when the interface loads, and cleared from the
// address bar and history so it is not left in a bookmark.
const linkCode =
  typeof window === 'undefined' ? undefined : takeSetupCode(window.location, window.history);

interface FirstRunSetupProps {
  signIn: (username: string, password: string) => Promise<PerformLoginResult>;
  /** Setup is finished, or was already done: show what comes after. */
  onDone: (outcome: SetupClaimOutcome | 'already-set-up') => void;
  /** The code from the first-run link; the one this page loaded with by default. */
  code?: string | undefined;
}

export function FirstRunSetup({
  signIn,
  onDone,
  code = linkCode,
}: FirstRunSetupProps): ReactElement {
  const { t } = useTranslation(['setup', 'security']);
  const adapter = useMemo(
    () =>
      createSetupAdapter({
        t,
        signIn,
        productSteps: [
          { id: 'role', title: t('setup:role.title'), render: (next) => <RoleStep next={next} /> },
        ],
        onAlreadySetUp: () => onDone('already-set-up'),
        onComplete: onDone,
      }),
    [t, signIn, onDone],
  );

  // The overlay scrolls when the wizard is taller than the window, and centres
  // with my-auto rather than align-items, which would clip the top.
  return (
    <div className="fixed inset-0 z-50 flex justify-center overflow-y-auto bg-scrim/60 backdrop-blur-sm pad">
      <div className="w-full max-w-xl my-auto">
        <div className="text-center mb-section">
          <div className="w-16 h-16 mx-auto mb-content flex-center rounded-2xl bg-brand-primary text-on-brand">
            <Activity className="w-8 h-8" />
          </div>
          <h1 className="heading-1 text-text-primary">{t('setup:welcome.title')}</h1>
          <p className="text-sm text-text-muted mt-tight">{t('setup:welcome.subtitle')}</p>
        </div>
        <SetupWizard adapter={adapter} code={code} />
        <p className="text-xs text-text-muted text-center mt-content">
          {t('setup:footer.copyright', { year: new Date().getFullYear() })}
        </p>
      </div>
    </div>
  );
}
