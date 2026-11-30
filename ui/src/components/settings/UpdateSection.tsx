/**
 * UpdateSection Component
 *
 * The Settings toggle for the daily automatic update (ADR-0012). It is off
 * until an operator turns it on; the daemon only saves the choice, and the
 * root-owned update timer reads it.
 */

import type { ReactElement } from 'react';
import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, failureFromResponse, toActionError } from '../../lib/apiError';
import { Card } from '../../shared/Card';
import { Toggle } from '../../shared/Toggle';
import { useActionError } from '../../shared/useActionError';
import { authFetch } from '../../stores/auth-store';
import type { UpdateSettings } from '../../types/generated/update-settings';
import { ActionErrorNotice } from '../ActionErrorNotice';

export const UPDATE_SETTINGS_ENDPOINT = '/api/v1/update/settings';

export function UpdateSection(): ReactElement {
  const { t } = useTranslation(['common', 'settings', 'errors']);
  const [settings, setSettings] = useState<UpdateSettings | null>(null);
  const [saving, setSaving] = useState(false);
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  // A failed save stays beside the toggle until the toggle is changed again.
  const {
    error: saveError,
    setError: setSaveError,
    clear: clearSaveError,
  } = useActionError([settings?.automatic]);

  const load = useCallback(async (): Promise<void> => {
    try {
      const response = await authFetch(UPDATE_SETTINGS_ENDPOINT);
      if (!response.ok) {
        setLoadError(await failureFromResponse(response));
        return;
      }
      setSettings((await response.json()) as UpdateSettings);
      setLoadError(null);
    } catch (thrown) {
      setLoadError(toActionError(thrown));
    }
  }, []);

  useEffect(() => {
    load().catch((thrown: unknown) => setLoadError(toActionError(thrown)));
  }, [load]);

  const save = async (automatic: boolean): Promise<void> => {
    setSaving(true);
    clearSaveError();
    try {
      const response = await authFetch(UPDATE_SETTINGS_ENDPOINT, {
        method: 'POST',
        body: JSON.stringify({ automatic }),
      });
      if (response.ok) {
        setSettings((await response.json()) as UpdateSettings);
      } else {
        setSaveError(await failureFromResponse(response));
      }
    } catch (thrown) {
      setSaveError(toActionError(thrown));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card title={t('settings:update.sectionTitle')}>
      <div className="stack" data-testid="settings-update-section">
        {settings ? (
          <>
            <Toggle
              label={t('settings:update.automatic')}
              description={t('settings:update.automaticDesc')}
              checked={settings.automatic}
              disabled={saving}
              onChange={(checked): void => {
                save(checked).catch((thrown: unknown) => setSaveError(toActionError(thrown)));
              }}
            />
            <div className="flex justify-between text-sm">
              <span className="text-text-muted">{t('settings:update.source')}</span>
              <span className="font-mono text-xs" data-testid="settings-update-source">
                {settings.source}
              </span>
            </div>
          </>
        ) : (
          !loadError && (
            <div className="text-sm text-text-muted">{t('settings:update.loading')}</div>
          )
        )}
        <ActionErrorNotice error={saveError ?? loadError} wrapperTestId="settings-update-error" />
      </div>
    </Card>
  );
}
