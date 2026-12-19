/**
 * stem's theme: the shared light/dark/system store (ui-shared themeStore)
 * under the `stem-theme` key, with storage refusals reported through stem's
 * logger. main.tsx calls `themeStore.applyStoredTheme()` before React mounts.
 */
import {
  createThemeStore,
  type ThemeState,
  useTheme as useSharedTheme,
} from '@mustardseednetworks/ui-shared/themeStore';
import { logWarn } from '../utils/logger';

export const themeStore = createThemeStore({
  storageKey: 'stem-theme',
  onStorageRefused: (access, key, error) =>
    logWarn(`Theme ${access} refused`, {
      component: 'useTheme',
      additionalData: { key, error: error instanceof Error ? error.message : String(error) },
    }),
});

export const useTheme = (): ThemeState => useSharedTheme(themeStore);
