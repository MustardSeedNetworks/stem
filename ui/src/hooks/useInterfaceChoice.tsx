/**
 * Choosing an interface from a picker (D-STEM-95). Every host interface is
 * listed; one Stem is not yet approved to use is labelled so, and choosing it
 * opens the approval prompt instead of selecting it. Once approved it is
 * selected and the list re-read, so the label clears without a reload.
 */
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApproveInterfaceDialog } from '../components/ApproveInterfaceDialog';
import type { InterfaceInfo } from '../types/api';

interface InterfaceChoice {
  /** Select name, or ask for its approval first. */
  choose: (name: string) => void;
  /** Picker options, each unapproved interface labelled as needing approval. */
  options: (interfaces: InterfaceInfo[]) => { value: string; label: string }[];
  /** The approval prompt; render it beside the picker. */
  dialog: ReactElement;
}

export function useInterfaceChoice(
  interfaces: InterfaceInfo[],
  select: (name: string) => void,
  refresh: () => void,
): InterfaceChoice {
  const { t } = useTranslation('settings');
  const [pending, setPending] = useState<string | null>(null);

  const choose = (name: string): void => {
    const iface = interfaces.find((candidate) => candidate.name === name);
    if (iface === undefined || iface.approved) {
      select(name);
      return;
    }
    setPending(name);
  };

  const options = (list: InterfaceInfo[]): { value: string; label: string }[] =>
    list.map((iface) => {
      const speed = iface.linkSpeed ? `${iface.linkSpeed.mbps} Mbps` : t('linkSpeed.unknownShort');
      return {
        value: iface.name,
        label: iface.approved
          ? `${iface.name} (${speed})`
          : `${iface.name} (${speed}) — ${t('interface.needsApproval')}`,
      };
    });

  const dialog = (
    <ApproveInterfaceDialog
      name={pending}
      onClose={() => setPending(null)}
      onApproved={(name) => {
        setPending(null);
        select(name);
        refresh();
      }}
    />
  );

  return { choose, options, dialog };
}
