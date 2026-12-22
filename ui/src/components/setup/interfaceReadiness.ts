/**
 * Stem's host readiness in first-run setup: the approval of the interface it
 * tests on (D-STEM-95). A fresh install approves none, so without it the
 * first test or reflector start is refused. A build that cannot send test
 * traffic needs no approval and reports nothing to do.
 */

import type { ReadinessCapability } from '@mustardseednetworks/auth-ui/setup';
import { readCapabilities } from '../../hooks/useCapabilities';
import { toActionError } from '../../lib/apiError';
import { fetchInterfaces, preferredInterface } from '../../lib/hostInterfaces';
import { approveInterface, INTERFACE_APPROVAL_ENDPOINT } from '../../lib/interfaceApproval';

interface InterfaceReadinessCopy {
  title: (name: string) => string;
  detail: string;
}

export function interfaceReadiness(copy: InterfaceReadinessCopy): ReadinessCapability {
  // The interface the shown item names, so the approval is for that one even
  // if another interface scores higher by the time it is confirmed.
  let offered: string | undefined;

  return {
    async load(signal) {
      try {
        if (!(await readCapabilities(signal)).testMaster.supported) {
          return { ready: true, items: [] };
        }
        const iface = preferredInterface(await fetchInterfaces(signal));
        offered = iface?.name;
        if (iface === undefined) {
          return { ready: false, items: [] };
        }
        const item = { id: 'interface', title: copy.title(iface.name), detail: copy.detail };
        return iface.approved
          ? { ready: true, items: [{ ...item, state: 'ready' }] }
          : {
              ready: false,
              items: [
                { ...item, state: 'approve', action: { route: INTERFACE_APPROVAL_ENDPOINT } },
              ],
            };
      } catch (thrown) {
        throw toActionError(thrown);
      }
    },
    async approve(target, password) {
      if (target.route !== INTERFACE_APPROVAL_ENDPOINT || offered === undefined) {
        throw new Error(`Stem has no readiness approval at ${target.route}.`);
      }
      try {
        await approveInterface(offered, password);
      } catch (thrown) {
        throw toActionError(thrown);
      }
    },
  };
}
