/**
 * localStorage that never throws (ui-shared), with each refusal reported
 * through stem's logger.
 */
import { createSafeStorage } from '@mustardseednetworks/ui-shared/storage';
import { logWarn } from './logger';

export const { getItem: safeGetItem, setItem: safeSetItem } = createSafeStorage(
  (access, key, error) =>
    logWarn(`localStorage ${access} refused`, {
      component: 'storage',
      additionalData: { key, error: error instanceof Error ? error.message : String(error) },
    }),
);
