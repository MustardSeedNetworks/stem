/**
 * Frame sizes on a VLAN. The size of a frame counts its tag, so the smallest and
 * the largest one with the same data are 4 bytes longer than without.
 */
import { useEffect } from 'react';
import type { FieldPath, FieldPathValue, FieldValues, UseFormReturn } from 'react-hook-form';
import { TAG_BYTES } from '../lib/linkLimits';
import { useIsTagged, useVlanStore } from '../stores/vlan-store';
import type { FrameMixEntry } from './frameMix';
import type { FrameSizeOption } from './frameSizes';

const UNTAGGED_LIMITS = [64, 1518];

/** The size to use in place of size, with or without a tag. */
export function sizeFor(tagged: boolean, size: number): number {
  if (tagged) return UNTAGGED_LIMITS.includes(size) ? size + TAG_BYTES : size;
  return UNTAGGED_LIMITS.includes(size - TAG_BYTES) ? size - TAG_BYTES : size;
}

export function mixFor(tagged: boolean, mix: readonly FrameMixEntry[]): FrameMixEntry[] {
  return mix.map((entry) => ({ ...entry, size: sizeFor(tagged, entry.size) }));
}

/** The sizes a form offers. */
export function useFrameSizeOptions(options: readonly FrameSizeOption[]): FrameSizeOption[] {
  const tagged = useIsTagged();
  return options.map((option) => ({ ...option, value: sizeFor(tagged, option.value) }));
}

/** What a field of frame sizes holds. */
function convert(tagged: boolean, value: unknown): unknown {
  if (typeof value === 'number') return sizeFor(tagged, value);
  if (!Array.isArray(value)) return value;
  return value.map((item: number | FrameMixEntry) =>
    typeof item === 'number'
      ? sizeFor(tagged, item)
      : { ...item, size: sizeFor(tagged, item.size) },
  );
}

interface TaggedSizesOptions<T extends FieldValues> {
  form: UseFormReturn<T>;
  /** The settings that the form's page keeps, and how they are changed. */
  config: T;
  setConfig: (config: T) => void;
  fields: FieldPath<T>[];
}

/**
 * Converts the chosen sizes once when a VLAN comes or goes, also when that happened
 * while the form was closed. Sizes that somebody typed since then stay as they are.
 */
export function useTaggedSizes<T extends FieldValues>(
  key: string,
  { form, config, setConfig, fields }: TaggedSizesOptions<T>,
): void {
  const tagged = useIsTagged();
  const isCurrent = useVlanStore(({ taggedSizes }) => taggedSizes.has(key) === tagged);
  const setSizesTagged = useVlanStore((state) => state.setSizesTagged);
  useEffect(() => {
    if (isCurrent) return;
    setSizesTagged(key, tagged);
    // The form can hold a refused value that the kept settings do not have.
    const next = { ...config };
    for (const name of fields) next[name] = convert(tagged, config[name]) as T[typeof name];
    setConfig(next);
    for (const name of fields) {
      const value = convert(tagged, form.getValues(name)) as FieldPathValue<T, typeof name>;
      form.setValue(name, value, { shouldValidate: true });
    }
  }, [config, fields, form, isCurrent, key, setConfig, setSizesTagged, tagged]);
}
