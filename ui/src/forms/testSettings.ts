import table from '../../../internal/services/modtypes/test_settings.json';

/**
 * Which settings each test uses, by their names in the run plan. The daemon
 * reads the same file, so a form cannot show a setting its tests ignore or hide
 * one they run with.
 */
const TEST_SETTINGS = new Map<string, readonly string[]>(Object.entries(table));

export function usesSetting(testType: string, setting: string): boolean {
  return TEST_SETTINGS.get(testType)?.includes(setting) ?? false;
}

/** Whether any of the tests uses the setting. */
export function anyUses(testTypes: readonly string[], setting: string): boolean {
  return testTypes.some((testType) => usesSetting(testType, setting));
}

/** The part of a config that the test uses. */
export function usedSettings<T extends object>(testType: string, config: T): Partial<T> {
  return Object.fromEntries(
    Object.entries(config).filter(([setting]) => usesSetting(testType, setting)),
  ) as Partial<T>;
}
