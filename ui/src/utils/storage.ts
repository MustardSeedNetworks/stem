/**
 * Safe wrappers around localStorage. Used by the persistent sidebar
 * to remember the collapsed state across reloads.
 */
import { logWarn } from './logger';

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : 'storage failed';
}

export function safeGetItem(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch (error) {
    logWarn('localStorage read refused', {
      component: 'storage',
      additionalData: { key, error: errorText(error) },
    });
    return null;
  }
}

export function safeSetItem(key: string, value: string): boolean {
  try {
    localStorage.setItem(key, value);
    return true;
  } catch (error) {
    logWarn('localStorage write refused', {
      component: 'storage',
      additionalData: { key, error: errorText(error) },
    });
    return false;
  }
}
