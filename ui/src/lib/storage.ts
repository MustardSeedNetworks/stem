/** localStorage for remembered preferences; a browser that blocks it is logged, not fatal. */
import { createSafeStorage } from '@mustardseednetworks/ui-shared/storage';
import { logWarn } from '../utils/logger';

export const safeStorage = createSafeStorage((access, key, error) => {
  logWarn('The browser refused to store a preference', {
    component: 'storage',
    additionalData: { access, key, error: error instanceof Error ? error.message : 'refused' },
  });
});
