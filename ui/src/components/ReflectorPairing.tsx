/**
 * Pairing, on the Reflector page (ADR-0017). It says whether this reflector is
 * paired and who is using it, makes and replaces the pairing code, and turns
 * pairing off. The code is on screen only until the operator says it is copied.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import { type ReactElement, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../lib/apiError';
import { endPairing, readPairing } from '../lib/pairing';
import type { ReflectorPairing as Pairing } from '../types/generated/reflector-pairing';
import type { ReflectorPairingCode } from '../types/generated/reflector-pairing-code';
import { ActionErrorNotice } from './ActionErrorNotice';
import { CopyCommandButton } from './help-drawer/CopyCommandButton';
import { MakePairingCodeDialog } from './MakePairingCodeDialog';

/** How often the card asks who is using the reflector. */
const REFRESH_MS = 5000;

export function ReflectorPairing({ supported }: { supported: boolean }): ReactElement | null {
  return supported ? <PairingCard /> : null;
}

function PairingCard(): ReactElement {
  const { t, i18n } = useTranslation('common');
  const [pairing, setPairing] = useState<Pairing | null>(null);
  const [code, setCode] = useState<string | null>(null);
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  useEffect(() => {
    let current = true;
    const refresh = (): void => {
      readPairing()
        .then((read) => {
          if (current) setPairing(read);
        })
        .catch((thrown: unknown) => {
          if (current) setError(toActionError(thrown));
        });
    };
    refresh();
    const timer = setInterval(refresh, REFRESH_MS);
    return () => {
      current = false;
      clearInterval(timer);
    };
  }, []);

  const made = (answer: ReflectorPairingCode): void => {
    setPairing(answer.pairing);
    setCode(answer.code);
    setAsking(false);
    setError(null);
  };
  const turnOff = async (): Promise<void> => {
    setBusy(true);
    setError(null);
    try {
      setPairing(await endPairing());
      setCode(null);
    } catch (thrown) {
      setError(toActionError(thrown));
    } finally {
      setBusy(false);
    }
  };
  const paired = pairing?.paired === true;

  return (
    <Card title={t('pairing.title')} data-testid="reflector-pairing">
      <div className="stack">
        <p className="text-sm text-text-secondary">{t('pairing.description')}</p>
        {pairing ? (
          <div>
            <StatusPill
              tone={paired ? 'success' : 'info'}
              label={paired ? t('pairing.on') : t('pairing.off')}
            />
          </div>
        ) : null}
        {pairing?.session ? (
          <p className="text-sm" data-testid="reflector-pairing-session">
            {t('pairing.session', {
              peer: pairing.session.peer,
              ends: new Date(pairing.session.endsAt).toLocaleTimeString(i18n.language),
            })}
          </p>
        ) : null}
        {pairing?.unreadable ? (
          <Alert tone="warning">
            <p data-testid="reflector-pairing-unreadable">{t('pairing.unreadable')}</p>
          </Alert>
        ) : null}
        {pairing?.restored ? (
          <Alert tone="warning">
            <p data-testid="reflector-pairing-restored">{t('pairing.restored')}</p>
          </Alert>
        ) : null}
        {pairing?.twoWay ? (
          <Alert tone="warning">
            <p data-testid="reflector-pairing-two-way">
              {pairing.twoWay === 'restart'
                ? t('pairing.twoWayRestart')
                : t('pairing.twoWayEnding')}
            </p>
          </Alert>
        ) : null}
        {code ? <NewCode code={code} onCopied={() => setCode(null)} /> : null}
        {paired ? <PairingDetails pairing={pairing} /> : null}
        <div className="flex flex-wrap gap-2">
          <Button
            variant={paired ? 'secondary' : 'primary'}
            onClick={() => setAsking(true)}
            disabled={pairing === null || busy}
            data-testid="reflector-pairing-make"
          >
            {paired ? t('pairing.replace') : t('pairing.make')}
          </Button>
          {paired ? (
            <Button
              onClick={() => void turnOff()}
              loading={busy}
              data-testid="reflector-pairing-off"
            >
              {t('pairing.turnOff')}
            </Button>
          ) : null}
        </div>
        <ActionErrorNotice error={error} wrapperTestId="reflector-pairing-error" />
      </div>
      <MakePairingCodeDialog
        open={asking}
        replaces={paired}
        onMade={made}
        onClose={() => setAsking(false)}
      />
    </Card>
  );
}

function NewCode({ code, onCopied }: { code: string; onCopied: () => void }): ReactElement {
  const { t } = useTranslation('common');
  return (
    <Alert tone="warning">
      <div className="stack" data-testid="reflector-pairing-code">
        <p>{t('pairing.codeOnce')}</p>
        <div className="flex items-start gap-2">
          <code className="break-all font-mono text-sm">{code}</code>
          <CopyCommandButton command={code} />
        </div>
        <div>
          <Button size="sm" onClick={onCopied} data-testid="reflector-pairing-copied">
            {t('pairing.codeCopied')}
          </Button>
        </div>
      </div>
    </Alert>
  );
}

function PairingDetails({ pairing }: { pairing: Pairing }): ReactElement {
  const { t } = useTranslation('common');
  return (
    <>
      {pairing.maxMbps ? (
        <p className="text-sm">{t('pairing.limited', { mbps: pairing.maxMbps })}</p>
      ) : null}
      <div className="text-sm">
        <p className="text-text-muted">{t('pairing.fingerprint')}</p>
        <p className="break-all font-mono text-xs">{pairing.fingerprint}</p>
      </div>
      <div className="stack text-sm" data-testid="reflector-pairing-firewall">
        <p className="text-text-muted">{t('pairing.firewall', { port: pairing.port })}</p>
        {pairing.firewall.map(({ tool, command }) => (
          <div key={tool} className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
            <span className="w-20 shrink-0">{tool}</span>
            <code className="basis-full break-words font-mono text-xs sm:basis-auto">
              {command}
            </code>
            <CopyCommandButton command={command} />
          </div>
        ))}
      </div>
    </>
  );
}
