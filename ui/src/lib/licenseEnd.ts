/** When a license ends, in the time zone of the browser. */
export function licenseEnd(iso: string, locale: string): string {
  return new Date(iso).toLocaleString(locale, { dateStyle: 'medium', timeStyle: 'short' });
}
