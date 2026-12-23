/**
 * The Account tab: password, passkeys, authenticator app and sign-out, on
 * the shared account security screen (auth-ui `account`), and the API tokens.
 */

import { AccountSecurity } from '@mustardseednetworks/auth-ui/account';
import { useAuthGate } from '@mustardseednetworks/auth-ui/signin';
import { useQueryClient } from '@tanstack/react-query';
import { type ReactElement, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { TOKENS_QUERY_KEY } from '../../lib/apiTokens';
import { createAccountAdapter } from '../auth/adapters';
import { ApiTokensSection } from './ApiTokensSection';

export function AccountTab(): ReactElement {
  const { t } = useTranslation(['security', 'recovery']);
  const { recheck } = useAuthGate();
  const client = useQueryClient();
  const adapter = useMemo(
    () =>
      createAccountAdapter(t, recheck, () => {
        void client.invalidateQueries({ queryKey: TOKENS_QUERY_KEY });
      }),
    [t, recheck, client],
  );
  return (
    <>
      <AccountSecurity adapter={adapter} onSignedOut={recheck} />
      <ApiTokensSection />
    </>
  );
}
