/**
 * The wizard's Stem step: which role this Stem runs in. It runs signed in,
 * after the claim, and saves the role through the same switch as the header's
 * role chip, so it can be changed there later. It starts on the role the
 * daemon is in, which needs no switch: a fresh daemon runs as Test Master,
 * and Reflector needs an adopted dataplane.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { RadioGroup } from '@mustardseednetworks/ui-shared/RadioGroup';
import { Repeat, Target } from 'lucide-react';
import { type ReactElement, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import * as v from 'valibot';
import { ROLE_ENDPOINT, type StemRole, useRole } from '../../contexts/RoleContext';
import { StemRoleSchema } from '../../schemas/role';
import { authFetch } from '../../stores/auth-store';
import { logWarn } from '../../utils/logger';
import { ActionErrorNotice } from '../ActionErrorNotice';

interface RoleStepProps {
  /** Moves the wizard on once the role is saved. */
  next: () => void;
}

export function RoleStep({ next }: RoleStepProps): ReactElement {
  const { t } = useTranslation('setup');
  const { role, setRole, isSwitchingRole, roleSwitchError } = useRole();
  const [selected, setSelected] = useState<StemRole>(role);
  const [touched, setTouched] = useState(false);
  const [saving, setSaving] = useState(false);

  // The daemon's role, unless the operator has already chosen; if it cannot
  // be read, the choice starts on the role this browser last saw.
  useEffect(() => {
    if (touched) return;
    let current = true;
    authFetch(ROLE_ENDPOINT)
      .then(async (response) => (response.ok ? ((await response.json()) as unknown) : undefined))
      .then((body) => {
        const reply = v.safeParse(v.object({ mode: StemRoleSchema }), body);
        if (current && reply.success) setSelected(reply.output.mode);
      })
      .catch((error: unknown) => {
        logWarn('setup-role-read-failed', {
          component: 'RoleStep',
          additionalData: { error: error instanceof Error ? error.message : 'request failed' },
        });
      });
    return () => {
      current = false;
    };
  }, [touched]);

  // setRole reports through the context: move on once the switch this step
  // started has finished without an error.
  useEffect(() => {
    if (!saving || isSwitchingRole) return;
    setSaving(false);
    if (roleSwitchError === null) next();
  }, [saving, isSwitchingRole, roleSwitchError, next]);

  return (
    <form
      className="stack"
      onSubmit={(event) => {
        event.preventDefault();
        setSaving(true);
        setRole(selected);
      }}
    >
      <RadioGroup
        label={t('role.label')}
        hint={t('role.subtitle')}
        name="stemRole"
        value={selected}
        disabled={saving}
        onValueChange={(value) => {
          setTouched(true);
          setSelected(value === 'test_master' ? 'test_master' : 'reflector');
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
      <ActionErrorNotice error={saving ? null : roleSwitchError} wrapperTestId="setup-role-error" />
      <div>
        <Button type="submit" variant="primary" loading={saving} data-testid="setup-role-finish">
          {t('role.finish')}
        </Button>
      </div>
    </form>
  );
}
