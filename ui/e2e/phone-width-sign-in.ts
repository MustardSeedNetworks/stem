/**
 * The phone-width gate's setup-command (MustardSeedNetworks/.github
 * phone-width.yml): ui-shared's runner with stem's sign-in. It runs under
 * plain `node`, so the local import carries `.ts`.
 */
import { runPhoneWidthSetup } from '@mustardseednetworks/ui-shared/e2e/phoneWidth';

import { signIn } from './helpers/sign-in.ts';

await runPhoneWidthSetup(signIn);
