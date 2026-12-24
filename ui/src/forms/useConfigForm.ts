/**
 * useConfigForm — shared react-hook-form wiring for stem's test-config forms.
 *
 * The seven ConfigForms (RFC 2544 / 2889, path checks, Y.1564, UDP probe, TSN,
 * TrafficGen) all hold their canonical state in app context (so the
 * test-runner page can read it on dispatch) and accept a `setConfig`
 * callback to push changes back. react-hook-form normally owns form
 * state internally — we keep both worlds happy by:
 *
 *   1. seeding useForm() with defaultValues = the current external config,
 *   2. subscribing to form.watch() and pushing every accepted change
 *      back to the parent via setConfig,
 *   3. running validation onChange so the UI shows inline errors at
 *      the field where the bad value was typed,
 *   4. keeping Run blocked while the form holds a change that was not
 *      pushed, so a run never uses other settings than the form shows.
 *
 * Callers register inputs with form.register('fieldName', { valueAsNumber:
 * true }) for numeric fields. The schema then coerces strings to numbers
 * (HTML inputs always emit strings) before the resolver runs.
 *
 * Forms with cross-field rules (Y.1564 FDV ≤ FD, PathCheck minRTT ≤ maxRTT,
 * TSN jitter ≤ latency) forward it to one of the fields in the schema, so
 * it renders as that field's error.
 */
import { valibotResolver } from '@hookform/resolvers/valibot';
import { useEffect, useId, useRef } from 'react';
import {
  type DefaultValues,
  type FieldPath,
  type FieldValues,
  type Resolver,
  type UseFormReturn,
  useForm,
} from 'react-hook-form';
import { useFormSettingsStore } from '../stores/form-settings-store';
import { anyUses } from './testSettings';

interface UseConfigFormOptions<TConfig extends FieldValues> {
  // The schema type is intentionally unknown — valibot's GenericSchema
  // generics don't compose with react-hook-form's FieldValues constraint
  // cleanly. The runtime contract is enforced by the schema itself; the
  // type-erased shape here just keeps callers from importing the valibot
  // type machinery at every call site.
  schema: unknown;
  config: TConfig;
  setConfig: (next: TConfig) => void;
  /** For a form that hides the settings its selected tests do not use. */
  selectedTests?: readonly string[];
}

/**
 * useConfigForm wires a parent-owned config object to react-hook-form
 * with valibot validation. Returns the standard react-hook-form API so
 * callers can register inputs and read errors normally.
 */
export function useConfigForm<TConfig extends FieldValues>(
  options: UseConfigFormOptions<TConfig>,
): UseFormReturn<TConfig> {
  const { schema, config, setConfig, selectedTests } = options;

  const form = useForm<TConfig>({
    resolver: valibotResolver(schema as never) as Resolver<TConfig>,
    defaultValues: config as DefaultValues<TConfig>,
    mode: 'onChange',
  });

  // Push every form change back to parent context, but only for
  // shape-valid values. If the resolver rejects a value, the field
  // stays in error state in react-hook-form's internal state and the
  // parent context is *not* updated — that prevents the test-runner
  // from seeing a bad config on dispatch. The form is then marked as not
  // usable, which blocks the run.
  const setConfigRef = useRef(setConfig);
  setConfigRef.current = setConfig;
  const id = useId();
  const setUsable = useFormSettingsStore((state) => state.setUsable);

  useEffect(() => {
    let changes = 0;
    const subscription = form.watch((values, { name }) => {
      // A field change names its field whether it came from a registered
      // input or from setValue (the frame-size checkboxes, the rate
      // presets); only form-wide events such as reset() carry no name.
      // Filtering on `type === 'change'` dropped every setValue write.
      if (name === undefined) return;
      // Run an extra parse to be sure cross-field constraints pass before
      // forwarding. Skipping invalid intermediate states keeps the parent
      // store consistent.
      const trigger = form.trigger;
      changes += 1;
      const change = changes;
      setUsable(id, false);
      void trigger().then((isValid) => {
        // A later change has its own check to answer for it.
        if (isValid && change === changes) {
          setConfigRef.current(values as TConfig);
          setUsable(id, true);
        }
      });
    });
    // A form that leaves the page takes its unsaved change with it.
    return () => {
      changes += 1;
      subscription.unsubscribe();
      setUsable(id, true);
    };
  }, [form, id, setUsable]);

  // A refused value in a field that has just been hidden would block Run with
  // no field to correct, so the last accepted value takes its place.
  const { errors } = form.formState;
  useEffect(() => {
    if (!selectedTests) return;
    for (const name of Object.keys(errors) as FieldPath<TConfig>[]) {
      if (!anyUses(selectedTests, name)) {
        form.setValue(name, config[name], { shouldValidate: true, shouldDirty: true });
      }
    }
  }, [config, errors, form, selectedTests]);

  return form;
}
