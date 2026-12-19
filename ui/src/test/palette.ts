/**
 * stem's colour tokens for the theme tests: the shared loader
 * (ui-shared test/palette) over stem's own stylesheets, in cascade order.
 */
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { loadPalette, type Mode } from '@mustardseednetworks/ui-shared/test/palette';

/** The ui/src directory, for tests that walk the source. */
export const src = resolve(dirname(fileURLToPath(import.meta.url)), '..');

/** Every `--color-*` hex token in effect in `mode`, keyed without the prefix. */
export function palette(mode: Mode): Map<string, string> {
  return loadPalette(mode, [join(src, 'theme/product-stem.css'), join(src, 'index.css')]);
}
