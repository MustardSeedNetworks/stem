/**
 * The VLAN the tests' frames go out on, beside the reflector's address. The priority
 * and this computer's address there matter only with a VLAN.
 */
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Select } from '@mustardseednetworks/ui-shared/Select';
import type { ChangeEvent, ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { usesSetting } from '../forms/testSettings';
import { isIPv4, isVlanId, MAX_VLAN_ID, useIsTagged, useVlanStore } from '../stores/vlan-store';

const PRIORITIES = ['0', '1', '2', '3', '4', '5', '6', '7'].map((value) => ({
  value,
  label: value,
}));

export function VlanFields(): ReactElement {
  const { t } = useTranslation('common');
  const { id, priority, source, setVlan } = useVlanStore();
  const wrongId = id.trim() !== '' && !isVlanId(id);
  const wrongSource = source.trim() !== '' && !isIPv4(source);

  return (
    <>
      <div className="w-44 max-w-full">
        <FormField
          label={t('vlan.id')}
          hint={t('vlan.idHelp')}
          {...(wrongId ? { error: t('vlan.badId', { max: MAX_VLAN_ID }) } : {})}
        >
          {(control) => (
            <Input
              {...control}
              name="vlanId"
              data-testid="vlan-id-input"
              inputMode="numeric"
              value={id}
              onChange={(e: ChangeEvent<HTMLInputElement>): void => setVlan({ id: e.target.value })}
            />
          )}
        </FormField>
      </div>
      {id.trim() === '' ? null : (
        <>
          <div className="w-36 max-w-full">
            <FormField label={t('vlan.priority')} hint={t('vlan.priorityHelp')}>
              {(control) => (
                <Select
                  {...control}
                  name="vlanPriority"
                  data-testid="vlan-priority-select"
                  value={String(priority)}
                  onValueChange={(value): void => setVlan({ priority: Number(value) })}
                  options={PRIORITIES}
                />
              )}
            </FormField>
          </div>
          <div className="w-52 max-w-full">
            <FormField
              label={t('vlan.source')}
              hint={t('vlan.sourceHelp')}
              {...(wrongSource ? { error: t('vlan.badSource') } : {})}
            >
              {(control) => (
                <Input
                  {...control}
                  name="vlanSource"
                  data-testid="vlan-source-input"
                  value={source}
                  onChange={(e: ChangeEvent<HTMLInputElement>): void =>
                    setVlan({ source: e.target.value })
                  }
                />
              )}
            </FormField>
          </div>
        </>
      )}
    </>
  );
}

/** What a VLAN changes for the tests, and which of them it does not reach. */
export function VlanNote({ tests }: { tests: readonly string[] }): ReactElement | null {
  const { t } = useTranslation('common');
  if (!useIsTagged()) return null;
  const untagged = tests.filter((test) => !usesSetting(test, 'vlanId'));
  return (
    <p className="w-full basis-full text-sm text-text-muted" data-testid="vlan-note">
      {t('vlan.sizes')}
      {untagged.length > 0 ? ` ${t('vlan.untagged', { tests: untagged.join(', ') })}` : ''}
    </p>
  );
}
