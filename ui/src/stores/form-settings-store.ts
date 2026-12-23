/**
 * The config forms on the page whose settings a run would not use: a field is in
 * error, or was changed and is still being checked. Such a form keeps its last
 * valid settings in the test store, so a run started then would be judged by
 * other limits than the ones on the screen.
 *
 * Its own store, because the test store takes its defaults from the forms.
 */
import { create } from 'zustand';

interface FormSettingsState {
  unusable: ReadonlySet<string>;
  setUsable: (form: string, usable: boolean) => void;
}

export const useFormSettingsStore = create<FormSettingsState>()((set) => ({
  unusable: new Set(),
  setUsable: (form, usable): void =>
    set(({ unusable }) => {
      if (unusable.has(form) !== usable) return {};
      const next = new Set(unusable);
      if (usable) next.delete(form);
      else next.add(form);
      return { unusable: next };
    }),
}));
