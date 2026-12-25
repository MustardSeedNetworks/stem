/**
 * The VLAN that every test's frames go out on. One for all forms, like the
 * reflector's address: it belongs to the way there and not to a test.
 *
 * Its own store, because the test store takes its defaults from the forms.
 */
import { create } from 'zustand';

/** What the operator typed. */
export interface VlanFields {
  /** Empty for frames without a tag. */
  id: string;
  priority: number;
  /** This computer's address in the VLAN; empty to use the port's VLAN interface. */
  source: string;
}

export const MAX_VLAN_ID = 4094;

const IPV4 = /^(25[0-5]|2[0-4]\d|1?\d?\d)(\.(25[0-5]|2[0-4]\d|1?\d?\d)){3}$/;

export const isVlanId = (id: string): boolean =>
  /^\d+$/.test(id.trim()) && Number(id) >= 1 && Number(id) <= MAX_VLAN_ID;

export const isIPv4 = (address: string): boolean => IPV4.test(address.trim());

/** Whether the daemon would refuse what was typed. */
export function isVlanUnusable({ id, source }: VlanFields): boolean {
  if (id.trim() === '') return false;
  return !isVlanId(id) || (source.trim() !== '' && !isIPv4(source));
}

/** The settings of a step on the VLAN, by their names in the run plan; none without one. */
export function vlanSettings({ id, priority, source }: VlanFields): object {
  if (!isVlanId(id)) return {};
  const address = source.trim();
  return {
    vlanId: Number(id),
    vlanPriority: priority,
    ...(address === '' ? {} : { vlanSource: address }),
  };
}

interface VlanState extends VlanFields {
  setVlan: (change: Partial<VlanFields>) => void;
  /** The forms whose kept frame sizes are for frames with a tag. */
  taggedSizes: ReadonlySet<string>;
  setSizesTagged: (form: string, tagged: boolean) => void;
}

export const useVlanStore = create<VlanState>()((set) => ({
  id: '',
  priority: 0,
  source: '',
  setVlan: (change): void => set(change),
  taggedSizes: new Set(),
  setSizesTagged: (form, tagged): void =>
    set(({ taggedSizes }) => {
      const next = new Set(taggedSizes);
      if (tagged) next.add(form);
      else next.delete(form);
      return { taggedSizes: next };
    }),
}));

/** Whether the tests' frames get a tag. */
export const useIsTagged = (): boolean => useVlanStore(({ id }) => isVlanId(id));
