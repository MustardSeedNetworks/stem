/**
 * The reflector this test master is paired with (ADR-0017): paste its pairing
 * code, or forget it. Shown when a selected test needs one.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { type ReactElement, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../lib/apiError';
import { forgetReflector, pairWithReflector, readPairedReflector } from '../lib/pairing';
import type { PairedReflector } from '../types/generated/paired-reflector';
import { ActionErrorNotice } from './ActionErrorNotice';

export function PairedReflectorCard(): ReactElement {
  const { t } = useTranslation(['common', 'settings']);
  const [reflector, setReflector] = useState<PairedReflector | null>(null);
  const [code, setCode] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  useEffect(() => {
    let current = true;
    readPairedReflector()
      .then((read) => {
        if (current) setReflector(read);
      })
      .catch((thrown: unknown) => {
        if (current) setError(toActionError(thrown));
      });
    return () => {
      current = false;
    };
  }, []);

  const change = async (request: Promise<PairedReflector>): Promise<void> => {
    setBusy(true);
    setError(null);
    try {
      setReflector(await request);
      setCode('');
    } catch (thrown) {
      setError(toActionError(thrown));
    } finally {
      setBusy(false);
    }
  };

  const ready = code.trim() !== '' && password !== '';
  return (
    <Card title={t('paired.title')} data-testid="paired-reflector">
      <div className="stack">
        <p className="text-sm text-text-secondary">{t('paired.description')}</p>
        {reflector?.paired ? (
          <>
            <p className="text-sm" data-testid="paired-reflector-address">
              {t('paired.with', { address: reflector.address })}
            </p>
            <div className="text-sm">
              <p className="text-text-muted">{t('pairing.fingerprint')}</p>
              <p className="break-all font-mono text-xs">{reflector.fingerprint}</p>
            </div>
            <p className="text-sm text-text-muted">{t('paired.forgetNote')}</p>
            <div>
              <Button
                onClick={() => void change(forgetReflector())}
                loading={busy}
                data-testid="paired-reflector-forget"
              >
                {t('paired.forget')}
              </Button>
            </div>
          </>
        ) : (
          <form
            className="stack"
            onSubmit={(event) => {
              event.preventDefault();
              if (!ready || busy) return;
              setPassword('');
              void change(pairWithReflector(code.trim(), password));
            }}
          >
            <FormField
              id="paired-reflector-code"
              label={t('paired.codeLabel')}
              hint={t('paired.codeHint')}
            >
              {(control) => (
                <Input
                  {...control}
                  // The code holds a secret, so it is not shown or remembered.
                  type="password"
                  autoComplete="off"
                  value={code}
                  disabled={busy}
                  onChange={(event) => setCode(event.target.value)}
                  data-testid="paired-reflector-code"
                />
              )}
            </FormField>
            <FormField
              id="paired-reflector-password"
              label={t('settings:daemon.passwordLabel')}
              hint={t('paired.passwordHint')}
            >
              {(control) => (
                <Input
                  {...control}
                  type="password"
                  autoComplete="current-password"
                  value={password}
                  disabled={busy}
                  onChange={(event) => setPassword(event.target.value)}
                  data-testid="paired-reflector-password"
                />
              )}
            </FormField>
            <div>
              <Button
                type="submit"
                variant="primary"
                loading={busy}
                disabled={!ready}
                data-testid="paired-reflector-pair"
              >
                {t('paired.pair')}
              </Button>
            </div>
          </form>
        )}
        <ActionErrorNotice error={error} wrapperTestId="paired-reflector-error" />
      </div>
    </Card>
  );
}
