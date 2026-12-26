/**
 * How fast the chosen interface's link is, and whether its driver or the operator
 * says so. Every rate a test may use depends on it, so without one no test runs.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { type FormEvent, type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../lib/apiError';
import { enterLinkSpeed } from '../lib/linkLimits';
import { linkSpeedText } from '../lib/linkSpeedText';
import type { InterfaceInfo } from '../types/api';
import { ActionErrorNotice } from './ActionErrorNotice';

interface LinkSpeedFieldProps {
  iface: InterfaceInfo;
  /** Re-reads the interfaces, whose speed has changed. */
  onChanged: () => void;
}

export function LinkSpeedField({ iface, onChanged }: LinkSpeedFieldProps): ReactElement {
  const { t } = useTranslation(['settings', 'common']);
  const { t: tCommon } = useTranslation('common');
  const speed = iface.linkSpeed;
  const [editing, setEditing] = useState(false);
  const [entry, setEntry] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  const save = async (mbps: number): Promise<void> => {
    setBusy(true);
    setError(null);
    try {
      await enterLinkSpeed(iface.name, mbps);
      setEditing(false);
      setEntry('');
      onChanged();
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setBusy(false);
    }
  };

  if (speed !== undefined && !editing) {
    return (
      <div className="flex items-center gap-2 text-sm" data-testid="link-speed">
        <div>
          <p>{t('linkSpeed.current', { speed: linkSpeedText(tCommon, speed) })}</p>
          {speed.source === 'virtual' ? <p>{t('linkSpeed.virtual')}</p> : null}
        </div>
        <Button size="sm" variant="secondary" onClick={() => setEditing(true)}>
          {t('linkSpeed.change')}
        </Button>
        {speed.source === 'entered' ? (
          <Button size="sm" variant="secondary" loading={busy} onClick={() => void save(0)}>
            {t('linkSpeed.clear')}
          </Button>
        ) : null}
        {error ? <ActionErrorNotice error={error} /> : null}
      </div>
    );
  }
  return (
    <form
      className="stack-sm"
      data-testid="link-speed-form"
      onSubmit={(event: FormEvent) => {
        event.preventDefault();
        void save(Number(entry));
      }}
    >
      <div className="flex items-end gap-2">
        <FormField label={t('linkSpeed.label')}>
          {(control) => (
            <Input
              {...control}
              type="number"
              min={1}
              step="any"
              value={entry}
              onChange={(event: React.ChangeEvent<HTMLInputElement>) =>
                setEntry(event.target.value)
              }
              data-testid="link-speed-input"
            />
          )}
        </FormField>
        <Button type="submit" size="sm" loading={busy} disabled={!(Number(entry) > 0)}>
          {t('linkSpeed.save')}
        </Button>
        {speed !== undefined ? (
          <Button size="sm" variant="secondary" onClick={() => setEditing(false)}>
            {t('common:buttons.cancel')}
          </Button>
        ) : null}
      </div>
      <p className="text-xs text-text-muted">
        {speed === undefined ? t('linkSpeed.unknown') : t('linkSpeed.lowerOnly')}
      </p>
      {error ? <ActionErrorNotice error={error} /> : null}
    </form>
  );
}
