import { vi } from 'vitest';

/** Puts the browser in Denver until mocks are restored. TZ has no effect in Vitest's threads. */
export function browserInDenver(): void {
  vi.spyOn(Date.prototype, 'toLocaleString').mockImplementation(function (
    this: Date,
    locales?: Intl.LocalesArgument,
    options?: Intl.DateTimeFormatOptions,
  ) {
    return new Intl.DateTimeFormat(locales, { timeZone: 'America/Denver', ...options })
      .format(this)
      .replaceAll('\u202f', ' ');
  });
}
