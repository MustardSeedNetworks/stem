/**
 * Whether the device at the run's peer is paired (ADR-0017). Shown when a
 * selected test runs only with a paired reflector.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useAppContext } from '../contexts/AppContext';
import { toActionError } from '../lib/apiError';
import { DEVICES_QUERY_KEY, fetchDevices } from '../lib/devices';
import { ActionErrorNotice } from './ActionErrorNotice';
import { PairDeviceDialog } from './devices/PairDeviceDialog';
import { PairingState } from './devices/PairingState';

export function PeerPairingCard(): ReactElement {
  const { t } = useTranslation('common');
  const { peer, peerPort } = useAppContext();
  const client = useQueryClient();
  const devices = useQuery({
    queryKey: DEVICES_QUERY_KEY,
    queryFn: ({ signal }) => fetchDevices(signal),
    refetchOnMount: 'always',
  });
  const [pairing, setPairing] = useState(false);

  const address = peer.trim();
  const device = devices.data?.devices.find((d) => d.address === address && d.port === peerPort);
  const paired = device?.pairing !== undefined && !device.pairing.damaged;

  return (
    <Card title={t('paired.title')} data-testid="peer-pairing">
      <div className="stack">
        <p className="text-sm text-text-secondary">{t('paired.description')}</p>
        {devices.error ? (
          <ActionErrorNotice
            error={toActionError(devices.error)}
            wrapperTestId="peer-pairing-error"
          />
        ) : null}
        {device ? (
          <>
            <p className="break-words font-medium text-text-primary">{device.name}</p>
            <PairingState pairing={device.pairing} />
          </>
        ) : null}
        {device && !paired ? (
          <div>
            <Button
              variant="primary"
              onClick={() => setPairing(true)}
              data-testid="peer-pairing-pair"
            >
              {t('paired.pair')}
            </Button>
          </div>
        ) : null}
        {devices.isSuccess && !device ? (
          <p className="text-sm" data-testid="peer-pairing-not-saved">
            {address === ''
              ? t('paired.noPeer')
              : t('paired.notSaved', { peer: `${address}:${peerPort}` })}
          </p>
        ) : null}
        {devices.isSuccess && !device && address !== '' ? (
          <div>
            <Link
              to="/devices"
              className="inline-flex min-h-11 items-center text-brand-primary hover:underline"
              data-testid="peer-pairing-devices"
            >
              {t('paired.openDevices')}
            </Link>
          </div>
        ) : null}
      </div>
      {pairing && device ? (
        <PairDeviceDialog
          device={device}
          onClose={() => setPairing(false)}
          onPaired={() => {
            setPairing(false);
            void client.invalidateQueries({ queryKey: DEVICES_QUERY_KEY });
          }}
        />
      ) : null}
    </Card>
  );
}
