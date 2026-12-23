/**
 * HeaderInterfaceSelector — compact interface picker for the top bar.
 *
 * Defaults to filtering for usable interfaces (`usable === true` from
 * /api/v1/interfaces). A small "Show all interfaces" toggle below
 * lets power users see virtual / down / unaddressed interfaces too.
 */

import { Checkbox } from '@mustardseednetworks/ui-shared/Checkbox';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Select } from '@mustardseednetworks/ui-shared/Select';
import { type ReactNode, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useInterfaceChoice } from '../hooks/useInterfaceChoice';
import type { InterfaceInfo } from '../types/api';
import { LinkSpeedField } from './LinkSpeedField';

interface HeaderInterfaceSelectorProps {
  interfaces: InterfaceInfo[];
  selectedInterface: string;
  onSelectInterface: (name: string) => void;
  /** Re-reads the interface list, after an interface is approved. */
  onRefresh: () => void;
  /** The control that acts on the chosen interface, on the picker's own line. */
  action?: ReactNode;
  className?: string;
}

export function HeaderInterfaceSelector({
  interfaces,
  selectedInterface,
  onSelectInterface,
  onRefresh,
  action,
  className = '',
}: HeaderInterfaceSelectorProps): React.ReactElement {
  const { t } = useTranslation(['common', 'settings']);
  const [showAll, setShowAll] = useState(false);
  const interfaceChoice = useInterfaceChoice(interfaces, onSelectInterface, onRefresh);

  const chosen = interfaces.find((iface) => iface.name === selectedInterface);

  const visibleInterfaces = useMemo(() => {
    if (showAll) {
      return interfaces;
    }
    const filtered = interfaces.filter((iface) => iface.usable === true);
    // If filtering yields nothing (e.g. dev box with only virtuals), fall
    // back to the full list so the dropdown is never empty.
    return filtered.length > 0 ? filtered : interfaces;
  }, [interfaces, showAll]);

  return (
    <div className={`flex max-w-full flex-col gap-2 ${className}`}>
      <div className="flex flex-wrap items-end gap-default">
        <div className="w-52 max-w-full">
          <FormField label={t('settings:interface.select')}>
            {(control) => (
              <Select
                {...control}
                value={selectedInterface}
                onValueChange={interfaceChoice.choose}
                placeholder={t('settings:interface.select')}
                options={interfaceChoice.options(visibleInterfaces)}
                data-testid="header-interface-select"
              />
            )}
          </FormField>
        </div>
        {action}
      </div>
      {interfaceChoice.dialog}
      {chosen ? <LinkSpeedField key={chosen.name} iface={chosen} onChanged={onRefresh} /> : null}
      <Checkbox checked={showAll} onChange={setShowAll} label={t('settings:interface.showAll')} />
    </div>
  );
}

export default HeaderInterfaceSelector;
