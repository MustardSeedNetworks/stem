/**
 * Creates an API token, confirmed with the administrator's password, then
 * shows it. That is the only time it can be seen, so the dialog then closes
 * only on its button, never on a stray click or Escape.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { CopyButton } from '@mustardseednetworks/ui-shared/CopyButton';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Modal } from '@mustardseednetworks/ui-shared/Modal';
import { RadioGroup } from '@mustardseednetworks/ui-shared/RadioGroup';
import { Select } from '@mustardseednetworks/ui-shared/Select';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../../lib/apiError';
import { createToken, type TokenScope } from '../../lib/apiTokens';
import { ActionErrorNotice } from '../ActionErrorNotice';

const MAX_NAME_LENGTH = 64;
const NEVER = 'never';
const EXPIRY_DAYS = ['30', '90', '365'];
const DEFAULT_EXPIRY = '90';

interface CreateTokenDialogProps {
  onClose: () => void;
  onCreated: () => void;
}

export function CreateTokenDialog({ onClose, onCreated }: CreateTokenDialogProps): ReactElement {
  const { t } = useTranslation(['settings', 'common']);
  const [name, setName] = useState('');
  const [scope, setScope] = useState<TokenScope>('read');
  const [expiry, setExpiry] = useState(DEFAULT_EXPIRY);
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const [secret, setSecret] = useState<string | null>(null);

  const ready = name.trim() !== '' && password !== '' && !busy;
  const create = async (): Promise<void> => {
    if (!ready) return;
    const entered = password;
    setPassword('');
    setBusy(true);
    setError(null);
    try {
      const created = await createToken(
        { name: name.trim(), scope, ...(expiry === NEVER ? {} : { days: Number(expiry) }) },
        entered,
      );
      setSecret(created.secret);
      onCreated();
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setBusy(false);
    }
  };

  if (secret !== null) {
    return (
      <Modal
        open
        onClose={onClose}
        title={t('settings:tokens.createdTitle')}
        closeLabel={t('common:buttons.close')}
        closeOnBackdrop={false}
        closeOnEscape={false}
        showCloseButton={false}
        data-testid="token-created-dialog"
        footer={
          <>
            <CopyButton
              text={secret}
              labels={{
                copy: t('settings:tokens.copy'),
                copied: t('settings:tokens.copied'),
                failed: t('settings:tokens.copyFailed'),
              }}
              data-testid="token-copy"
            />
            <Button variant="primary" onClick={onClose} data-testid="token-done">
              {t('settings:tokens.done')}
            </Button>
          </>
        }
      >
        <div className="stack">
          <Alert tone="warning">{t('settings:tokens.shownOnce')}</Alert>
          <code
            className="figure block break-all rounded bg-surface-raised p-3 text-sm text-text-primary"
            data-testid="token-secret"
          >
            {secret}
          </code>
        </div>
      </Modal>
    );
  }

  return (
    <Modal
      open
      onClose={onClose}
      title={t('settings:tokens.createTitle')}
      closeLabel={t('common:buttons.close')}
      busy={busy}
      closeOnBackdrop={false}
      data-testid="create-token-dialog"
      footer={
        <>
          <Button onClick={onClose} disabled={busy}>
            {t('common:buttons.cancel')}
          </Button>
          <Button
            variant="primary"
            onClick={() => void create()}
            loading={busy}
            disabled={!ready}
            data-testid="create-token-confirm"
          >
            {t('settings:tokens.create')}
          </Button>
        </>
      }
    >
      <form
        className="stack-lg"
        onSubmit={(event) => {
          event.preventDefault();
          void create();
        }}
      >
        <FormField
          id="token-name"
          label={t('settings:tokens.name')}
          hint={t('settings:tokens.nameHint')}
        >
          {(control) => (
            <Input
              {...control}
              value={name}
              maxLength={MAX_NAME_LENGTH}
              disabled={busy}
              onChange={(event) => setName(event.target.value)}
              data-autofocus=""
              data-testid="token-name"
            />
          )}
        </FormField>
        <RadioGroup
          name="token-scope"
          label={t('settings:tokens.scope')}
          value={scope}
          onValueChange={(value) => {
            setScope(value as TokenScope);
            // A token that can start runs has to expire.
            if (value === 'run' && expiry === NEVER) setExpiry(DEFAULT_EXPIRY);
          }}
          disabled={busy}
          options={[
            {
              value: 'read',
              label: t('settings:tokens.scopeRead'),
              description: t('settings:tokens.scopeReadHint'),
              'data-testid': 'token-scope-read',
            },
            {
              value: 'run',
              label: t('settings:tokens.scopeRun'),
              description: t('settings:tokens.scopeRunHint'),
              'data-testid': 'token-scope-run',
            },
          ]}
        />
        <FormField
          id="token-expiry"
          label={t('settings:tokens.expiry')}
          {...(scope === 'run' ? { hint: t('settings:tokens.runExpires') } : {})}
        >
          {(control) => (
            <Select
              {...control}
              value={expiry}
              onValueChange={setExpiry}
              disabled={busy}
              data-testid="token-expiry"
              options={[
                ...EXPIRY_DAYS.map((days) => ({
                  value: days,
                  label: t('settings:tokens.expiryDays', { count: Number(days) }),
                })),
                ...(scope === 'run'
                  ? []
                  : [{ value: NEVER, label: t('settings:tokens.expiryNever') }]),
              ]}
            />
          )}
        </FormField>
        <FormField
          id="token-password"
          label={t('settings:daemon.passwordLabel')}
          hint={t('settings:tokens.passwordHint')}
        >
          {(control) => (
            <Input
              {...control}
              type="password"
              autoComplete="current-password"
              value={password}
              disabled={busy}
              onChange={(event) => setPassword(event.target.value)}
              data-testid="token-password"
            />
          )}
        </FormField>
        <ActionErrorNotice error={error} wrapperTestId="create-token-error" />
      </form>
    </Modal>
  );
}
