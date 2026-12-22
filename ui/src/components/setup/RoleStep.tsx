/**
 * The wizard's Stem step: which role this Stem runs in. It runs signed in,
 * after the claim, and saves the role through the same switch as the header's
 * role chip, so it can be changed there later. It starts on the role the
 * daemon is in, which needs no switch: a fresh daemon runs as Test Master,
 * and Reflector needs an adopted dataplane.
 *
 * A Reflector can also be set to start with the service, on an interface
 * chosen here; one that is not approved yet is approved in place.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { RadioGroup } from '@mustardseednetworks/ui-shared/RadioGroup';
import { Select } from '@mustardseednetworks/ui-shared/Select';
import { Toggle } from '@mustardseednetworks/ui-shared/Toggle';
import { Repeat, Target } from 'lucide-react';
import { type ReactElement, useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type StemRole, useRole } from '../../contexts/RoleContext';
import { useCapabilities } from '../../hooks/useCapabilities';
import { useInterfaceChoice } from '../../hooks/useInterfaceChoice';
import { type ApiError, toActionError } from '../../lib/apiError';
import { fetchInterfaces, preferredInterface } from '../../lib/hostInterfaces';
import { saveReflectorAutostart } from '../../lib/reflectorAutostart';
import { useTestStore } from '../../stores/test-store';
import type { InterfaceInfo } from '../../types/api';
import { ActionErrorNotice } from '../ActionErrorNotice';

interface RoleStepProps {
  /** Moves the wizard on once the role is saved. */
  next: () => void;
}

export function RoleStep({ next }: RoleStepProps): ReactElement {
  const { t } = useTranslation(['setup', 'settings']);
  const { role, setRole, isSwitchingRole, roleSwitchError } = useRole();
  const { reflector } = useCapabilities();
  const profile = useTestStore((state) => state.reflectorProfile);
  // The daemon's role, unless the operator has already chosen.
  const [chosen, setChosen] = useState<StemRole | null>(null);
  const selected = chosen ?? role;
  const [atBoot, setAtBoot] = useState(false);
  const [interfaces, setInterfaces] = useState<InterfaceInfo[]>([]);
  const [interfaceName, setInterfaceName] = useState('');
  const [saving, setSaving] = useState(false);
  const [savingBoot, setSavingBoot] = useState(false);
  const [bootError, setBootError] = useState<ApiError | null>(null);

  const startsAtBoot = selected === 'reflector' && reflector.supported && atBoot;

  const loadInterfaces = useCallback((): void => {
    fetchInterfaces()
      .then((list) => {
        setInterfaces(list);
        const preferred = preferredInterface(list);
        if (preferred?.approved) {
          setInterfaceName((current) => current || preferred.name);
        }
      })
      .catch((thrown: unknown) => setBootError(toActionError(thrown)));
  }, []);
  const interfaceChoice = useInterfaceChoice(interfaces, setInterfaceName, loadInterfaces);

  // setRole reports through the context: move on once the switch this step
  // started has finished without an error.
  useEffect(() => {
    if (!saving || isSwitchingRole) return;
    setSaving(false);
    if (roleSwitchError === null) next();
  }, [saving, isSwitchingRole, roleSwitchError, next]);

  const submit = async (): Promise<void> => {
    setBootError(null);
    if (startsAtBoot) {
      setSavingBoot(true);
      try {
        await saveReflectorAutostart({ enabled: true, interface: interfaceName, profile });
      } catch (thrown) {
        setBootError(toActionError(thrown));
        return;
      } finally {
        setSavingBoot(false);
      }
    }
    setSaving(true);
    setRole(selected);
  };

  const busy = saving || savingBoot;

  return (
    <>
      <form
        className="stack"
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <RadioGroup
          label={t('role.label')}
          hint={t('role.subtitle')}
          name="stemRole"
          value={selected}
          disabled={busy}
          onValueChange={(value) => {
            setChosen(value === 'test_master' ? 'test_master' : 'reflector');
          }}
          options={[
            {
              value: 'reflector',
              label: (
                <span className="inline-flex items-center gap-2">
                  <Repeat className="h-4 w-4" aria-hidden="true" />
                  {t('role.reflector.title')}
                </span>
              ),
              description: t('role.reflector.description'),
              'data-testid': 'setup-role-reflector',
            },
            {
              value: 'test_master',
              label: (
                <span className="inline-flex items-center gap-2">
                  <Target className="h-4 w-4" aria-hidden="true" />
                  {t('role.testMaster.title')}
                </span>
              ),
              description: t('role.testMaster.description'),
              'data-testid': 'setup-role-test-master',
            },
          ]}
        />
        {selected === 'reflector' && reflector.supported ? (
          <Toggle
            checked={atBoot}
            onChange={(on) => {
              setAtBoot(on);
              setBootError(null);
              if (on) loadInterfaces();
            }}
            label={t('role.startAtBoot')}
            description={t('role.startAtBootHint')}
            disabled={busy}
            data-testid="setup-role-at-boot"
          />
        ) : null}
        {startsAtBoot ? (
          <FormField label={t('settings:interface.select')}>
            {(control) => (
              <Select
                {...control}
                value={interfaceName}
                onValueChange={interfaceChoice.choose}
                placeholder={t('settings:interface.select')}
                options={interfaceChoice.options(interfaces)}
                disabled={busy}
                data-testid="setup-role-interface"
              />
            )}
          </FormField>
        ) : null}
        <ActionErrorNotice error={bootError} wrapperTestId="setup-role-boot-error" />
        <ActionErrorNotice
          error={saving ? null : roleSwitchError}
          wrapperTestId="setup-role-error"
        />
        <div>
          <Button
            type="submit"
            variant="primary"
            loading={busy}
            disabled={startsAtBoot && interfaceName === ''}
            data-testid="setup-role-finish"
          >
            {t('role.finish')}
          </Button>
        </div>
      </form>
      {/* Beside the form, not in it: the prompt has its own to submit. */}
      {interfaceChoice.dialog}
    </>
  );
}
