/**
 * @fileoverview Stem - IMIX / EMIX editor
 * @description The mixed-size stream a step measures after its fixed sizes:
 *              off, or a list of frame sizes with integer weights. RFC 2544
 *              calls it IMIX and offers Simple IMIX; Y.1564 calls it EMIX and
 *              holds every size to the 70-byte payload minimum.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Checkbox } from '@mustardseednetworks/ui-shared/Checkbox';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { type ReactElement, useEffect, useId } from 'react';
import { useTranslation } from 'react-i18next';
import {
  DEFAULT_EMIX,
  type FrameMixEntry,
  type FrameMixError,
  frameMixError,
  frameMixMean,
  MAX_FRAME_MIX_ENTRIES,
  MAX_FRAME_MIX_SIZE,
  MAX_FRAME_MIX_WEIGHT,
  MIN_FRAME_MIX_SIZE,
  SIMPLE_IMIX,
} from '../forms/frameMix';
import { MIN_EXTENDED_FRAME_SIZE } from '../forms/frameSizes';
import { mixFor } from '../forms/taggedSizes';
import { TAG_BYTES } from '../lib/linkLimits';
import { useFormSettingsStore } from '../stores/form-settings-store';
import { useIsTagged } from '../stores/vlan-store';

export type FrameMixKind = 'imix' | 'emix';

interface FrameMixEditorProps {
  kind: FrameMixKind;
  /** The mix, or undefined when the step measures only its fixed sizes. */
  value: FrameMixEntry[] | undefined;
  onChange: (mix: FrameMixEntry[] | undefined) => void;
}

/** "64:7, 570:4, 1518:1", the form the summary and the CLI share. */
export function formatFrameMix(mix: readonly FrameMixEntry[]): string {
  return mix.map((entry) => `${entry.size}:${entry.weight}`).join(', ');
}

export function FrameMixEditor({ kind, value, onChange }: FrameMixEditorProps): ReactElement {
  const { t } = useTranslation('settings');
  const tagged = useIsTagged();
  const minSize =
    (kind === 'emix' ? MIN_EXTENDED_FRAME_SIZE : MIN_FRAME_MIX_SIZE) + (tagged ? TAG_BYTES : 0);
  const simple = mixFor(tagged, SIMPLE_IMIX);
  const preset = kind === 'emix' ? mixFor(tagged, DEFAULT_EMIX) : simple;
  const mixError = value ? frameMixError(value, minSize) : undefined;
  // The form's schema does not know of the VLAN, so a size without room for the tag is
  // kept from running here.
  const id = useId();
  const setUsable = useFormSettingsStore((state) => state.setUsable);
  useEffect(() => {
    setUsable(id, mixError === undefined);
    return () => setUsable(id, true);
  }, [id, mixError, setUsable]);
  // Literal keys, so the locale gate can see every one this editor uses.
  const copy =
    kind === 'emix'
      ? {
          toggle: t('testConfig.frameMix.emixToggle'),
          hint: t('testConfig.frameMix.emixHint', { min: minSize }),
        }
      : { toggle: t('testConfig.frameMix.imixToggle'), hint: t('testConfig.frameMix.imixHint') };
  const errorText: Record<FrameMixError, string> = {
    count: t('testConfig.frameMix.errors.count'),
    size: t('testConfig.frameMix.errors.size', { min: minSize }),
    emixSize: t('testConfig.frameMix.errors.emixSize', { min: minSize }),
    weight: t('testConfig.frameMix.errors.weight'),
    duplicate: t('testConfig.frameMix.errors.duplicate'),
  };

  const update = (index: number, field: keyof FrameMixEntry, raw: string): void => {
    if (!value) return;
    onChange(value.map((entry, i) => (i === index ? { ...entry, [field]: Number(raw) } : entry)));
  };

  const nextSize = (): number => {
    const largest = Math.max(minSize, ...(value ?? []).map((entry) => entry.size));
    return Math.min(largest + 64, MAX_FRAME_MIX_SIZE);
  };

  return (
    <div data-testid={`${kind}-editor`} className="stack-sm">
      <Checkbox
        data-testid={`${kind}-toggle`}
        checked={value !== undefined}
        onChange={(on) => onChange(on ? preset : undefined)}
        label={copy.toggle}
        description={copy.hint}
      />
      {value ? (
        <FormField
          group
          size="lg"
          label={kind.toUpperCase()}
          error={mixError ? errorText[mixError] : undefined}
        >
          <div className="stack-sm">
            {kind === 'imix' ? (
              <Button
                variant="secondary"
                size="sm"
                data-testid="imix-simple"
                onClick={() => onChange(simple)}
              >
                {t('testConfig.frameMix.simple', { mix: formatFrameMix(simple) })}
              </Button>
            ) : null}
            <div className="grid grid-cols-[1fr_1fr_auto] gap-compact items-center">
              <span className="text-xs text-text-muted">{t('testConfig.frameMix.size')}</span>
              <span className="text-xs text-text-muted">{t('testConfig.frameMix.weight')}</span>
              <span />
              {value.map((entry, index) => {
                const n = index + 1;
                return [
                  <Input
                    key={`size-${n}`}
                    type="number"
                    min={minSize}
                    max={MAX_FRAME_MIX_SIZE}
                    step={1}
                    value={entry.size}
                    aria-label={t('testConfig.frameMix.sizeAria', { n })}
                    data-testid={`${kind}-size-${index}`}
                    onChange={(event) => update(index, 'size', event.target.value)}
                  />,
                  <Input
                    key={`weight-${n}`}
                    type="number"
                    min={1}
                    max={MAX_FRAME_MIX_WEIGHT}
                    step={1}
                    value={entry.weight}
                    aria-label={t('testConfig.frameMix.weightAria', { n })}
                    data-testid={`${kind}-weight-${index}`}
                    onChange={(event) => update(index, 'weight', event.target.value)}
                  />,
                  <Button
                    key={`remove-${n}`}
                    variant="ghost"
                    size="sm"
                    aria-label={t('testConfig.frameMix.removeAria', { n })}
                    data-testid={`${kind}-remove-${index}`}
                    disabled={value.length === 1}
                    onClick={() => onChange(value.filter((_, i) => i !== index))}
                  >
                    {t('testConfig.frameMix.remove')}
                  </Button>,
                ];
              })}
            </div>
            <Button
              variant="secondary"
              size="sm"
              data-testid={`${kind}-add`}
              disabled={value.length >= MAX_FRAME_MIX_ENTRIES}
              onClick={() => onChange([...value, { size: nextSize(), weight: 1 }])}
            >
              {t('testConfig.frameMix.add')}
            </Button>
            <div className="text-xs text-text-muted" data-testid={`${kind}-mean`}>
              {t('testConfig.frameMix.mean', { mean: frameMixMean(value).toFixed(2) })}
            </div>
          </div>
        </FormField>
      ) : null}
    </div>
  );
}
