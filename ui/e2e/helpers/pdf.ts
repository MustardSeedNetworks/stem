import { inflateSync } from 'node:zlib';

/**
 * The text of a Stem report, for a spec to look something up in. A page draws
 * glyph numbers, and each of the report's two fonts has a map from those to
 * characters, so every drawn string is read with both maps, one per line.
 */
export function pdfText(pdf: Buffer): string {
  const streams = [...pdf.toString('latin1').matchAll(/stream\r?\n([\s\S]*?)\r?\nendstream/g)].map(
    ([, body = '']) => {
      try {
        return inflateSync(Buffer.from(body, 'latin1')).toString('latin1');
      } catch {
        return body; // the font maps are not compressed
      }
    },
  );
  const fonts = streams
    .filter((stream) => stream.includes('begincmap'))
    .map(
      (map) =>
        new Map(
          [...map.matchAll(/<([0-9A-F]{4})>\s*(?:<\1>\s*)?<([0-9A-F]{4})>/gi)].map(
            ([, glyph = '', character = '']) => [
              glyph.toUpperCase(),
              String.fromCodePoint(Number.parseInt(character, 16)),
            ],
          ),
        ),
    );
  const drawn = streams.flatMap((stream) => [...stream.matchAll(/\[([^\]]*)\] TJ/g)]);
  return drawn
    .flatMap(([, line = '']) =>
      fonts.map((font) =>
        [...line.matchAll(/<([0-9A-F]+)>/gi)]
          .flatMap(([, glyphs = '']) => glyphs.match(/.{4}/g) ?? [])
          .map((glyph) => font.get(glyph.toUpperCase()) ?? '')
          .join(''),
      ),
    )
    .join('\n');
}
