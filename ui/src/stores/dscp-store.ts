/**
 * The DSCP value of every test's frames. One for all forms, like the VLAN: it belongs to
 * the way to the reflector and not to a test.
 */
import { create } from 'zustand';

export const MAX_DSCP = 63;

const isDscp = (value: string): boolean => /^\d+$/.test(value.trim()) && Number(value) <= MAX_DSCP;

/** Whether the daemon would refuse what was typed. */
export const isDscpUnusable = (value: string): boolean => value.trim() !== '' && !isDscp(value);

/** The setting of a step by its name in the run plan; none when nothing was typed. */
export const dscpSettings = (value: string): object =>
  isDscp(value) ? { dscp: Number(value) } : {};

interface DscpState {
  /** What the operator typed; empty to send 0 and compare nothing. */
  value: string;
  setValue: (value: string) => void;
}

export const useDscpStore = create<DscpState>()((set) => ({
  value: '',
  setValue: (value): void => set({ value }),
}));
