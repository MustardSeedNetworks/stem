/** The DSCP value the tests' frames go out with, beside their VLAN. */
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import type { ChangeEvent, ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { usesSetting } from '../forms/testSettings';
import { isDscpUnusable, MAX_DSCP, useDscpStore } from '../stores/dscp-store';

export function DscpField(): ReactElement {
  const { t } = useTranslation('common');
  const { value, setValue } = useDscpStore();
  return (
    <div className="w-52 max-w-full">
      <FormField
        label={t('dscp.value')}
        hint={t('dscp.valueHelp')}
        {...(isDscpUnusable(value) ? { error: t('dscp.badValue', { max: MAX_DSCP }) } : {})}
      >
        {(control) => (
          <Input
            {...control}
            name="dscp"
            data-testid="dscp-input"
            inputMode="numeric"
            value={value}
            onChange={(e: ChangeEvent<HTMLInputElement>): void => setValue(e.target.value)}
          />
        )}
      </FormField>
    </div>
  );
}

/** Which of the tests the value does not reach. */
export function DscpNote({ tests }: { tests: readonly string[] }): ReactElement | null {
  const { t } = useTranslation('common');
  const value = useDscpStore((state) => state.value);
  const unmarked = tests.filter((test) => !usesSetting(test, 'dscp'));
  if (value.trim() === '' || unmarked.length === 0) return null;
  return (
    <p className="w-full basis-full text-sm text-text-muted" data-testid="dscp-note">
      {t('dscp.unmarked', { tests: unmarked.join(', ') })}
    </p>
  );
}
