/**
 * The Account tab: password, passkeys, authenticator app and sign-out, on
 * the shared account security screen (auth-ui `account`), and the API tokens.
 */

import { AccountSecurity } from '@mustardseednetworks/auth-ui/account';
import { useAuthGate } from '@mustardseednetworks/auth-ui/signin';
import { type ReactElement, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { createAccountAdapter } from '../auth/adapters';
import { ApiTokensSection } from './ApiTokensSection';

export function AccountTab(): ReactElement {
  const { t } = useTranslation(['security', 'recovery']);
  const { recheck } = useAuthGate();
  const adapter = useMemo(() => createAccountAdapter(t, recheck), [t, recheck]);
  return (
    <>
      <AccountSecurity adapter={adapter} onSignedOut={recheck} />
      <ApiTokensSection />
    </>
  );
}
