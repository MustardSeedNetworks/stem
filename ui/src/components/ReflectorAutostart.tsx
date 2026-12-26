/**
 * Start at boot, on the Reflector page (stem#2353). It says what the daemon
 * has recorded, which can differ from the interface and profile selected on
 * the page, and offers to record those instead.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { Toggle } from '@mustardseednetworks/ui-shared/Toggle';
import { type ReactElement, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useRole } from '../contexts/RoleContext';
import { type ApiError, toActionError } from '../lib/apiError';
import {
  type AutostartRequest,
  readReflectorConfig,
  saveReflectorAutostart,
} from '../lib/reflectorAutostart';
import type { ReflectorConfig } from '../types/generated/reflector-config';
import { ActionErrorNotice } from './ActionErrorNotice';
import { StartErrorNotice } from './StartErrorNotice';
import type { ReflectorProfile } from './settings/types';

interface AutostartCardProps {
  /** The interface and profile selected on the page. */
  interfaceName: string;
  profile: ReflectorProfile;
  /** The interface was approved from the refusal here. */
  onApproved: (name: string) => void;
}

interface ReflectorAutostartProps extends AutostartCardProps {
  /** False where this build has no reflector to start. */
  supported: boolean;
}

export function ReflectorAutostart({
  supported,
  ...card
}: ReflectorAutostartProps): ReactElement | null {
  return supported ? <AutostartCard {...card} /> : null;
}

function AutostartCard({ interfaceName, profile, onApproved }: AutostartCardProps): ReactElement {
  const { t } = useTranslation(['common', 'settings']);
  const profileNames: Record<ReflectorProfile, string> = {
    netally: t('settings:reflector.profiles.netally'),
    msn: t('settings:reflector.profiles.msn'),
    all: t('settings:reflector.profiles.all'),
    custom: t('settings:reflector.profiles.custom'),
  };
  const [recorded, setRecorded] = useState<ReflectorConfig | null>(null);
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [saveError, setSaveError] = useState<ApiError | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let current = true;
    readReflectorConfig()
      .then((config) => {
        if (current) setRecorded(config);
      })
      .catch((thrown: unknown) => {
        if (current) setLoadError(toActionError(thrown));
      });
    return () => {
      current = false;
    };
  }, []);

  const { role, markRoleSaved } = useRole();
  const save = async (request: AutostartRequest): Promise<void> => {
    setSaving(true);
    setSaveError(null);
    try {
      setRecorded(await saveReflectorAutostart(request));
      // Turning it on saves the Reflector role, whichever one is on screen.
      markRoleSaved(request.enabled ? 'reflector' : role);
    } catch (thrown) {
      setSaveError(toActionError(thrown));
    } finally {
      setSaving(false);
    }
  };
  const selection: AutostartRequest = { enabled: true, interface: interfaceName, profile };

  const enabled = recorded?.autostart === true;
  const differs =
    enabled &&
    interfaceName !== '' &&
    (recorded.interface !== interfaceName || recorded.profile !== profile);

  return (
    <Card data-testid="reflector-autostart">
      <div className="stack">
        <Toggle
          checked={enabled}
          onChange={(on) => {
            void save(on ? selection : { enabled: false });
          }}
          label={t('reflector.autostart.label')}
          description={
            enabled
              ? t('reflector.autostart.recorded', {
                  interface: recorded.interface,
                  profile: profileNames[recorded.profile],
                })
              : t('reflector.autostart.off')
          }
          disabled={recorded === null || saving || (!enabled && interfaceName === '')}
          data-testid="reflector-autostart-toggle"
        />
        {differs ? (
          <div>
            <Button
              variant="secondary"
              size="sm"
              loading={saving}
              onClick={() => {
                void save(selection);
              }}
              data-testid="reflector-autostart-update"
            >
              {t('reflector.autostart.useSelection', {
                interface: interfaceName,
                profile: profileNames[profile],
              })}
            </Button>
          </div>
        ) : null}
        <ActionErrorNotice error={loadError} />
        {saveError ? (
          <StartErrorNotice
            error={saveError}
            interfaceName={interfaceName}
            onApproved={(name) => {
              setSaveError(null);
              onApproved(name);
            }}
          />
        ) : null}
      </div>
    </Card>
  );
}
