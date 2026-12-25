/**
 * DevicesPage — the saved reflectors: add, change, remove, and probe one.
 *
 * Without a Pro licence the ones left can still be seen and removed. A probe is
 * a run like any other, so there is none while a test or the reflector runs.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { ConfirmDialog } from '@mustardseednetworks/ui-shared/ConfirmDialog';
import { EmptyState } from '@mustardseednetworks/ui-shared/EmptyState';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { PageLoader } from '@mustardseednetworks/ui-shared/PageLoader';
import { Select } from '@mustardseednetworks/ui-shared/Select';
import { StatusPill, type StatusTone } from '@mustardseednetworks/ui-shared/StatusPill';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ActionErrorNotice } from '../components/ActionErrorNotice';
import { DeviceDialog } from '../components/devices/DeviceDialog';
import { PairDeviceDialog } from '../components/devices/PairDeviceDialog';
import { PairingState } from '../components/devices/PairingState';
import { RoleGuard } from '../components/RoleGuard';
import { StartErrorNotice } from '../components/StartErrorNotice';
import { VlanFields } from '../components/VlanFields';
import { useAppContext } from '../contexts/AppContext';
import { useLicense } from '../contexts/LicenseContext';
import { useInterfaceChoice } from '../hooks/useInterfaceChoice';
import { type ApiError, toActionError } from '../lib/apiError';
import {
  DEVICES_FEATURE,
  DEVICES_QUERY_KEY,
  type Device,
  type DeviceProbe,
  fetchDevices,
  forgetPairing,
  probeDevice,
  removeDevice,
} from '../lib/devices';
import { failureText } from '../lib/failureText';
import { isVlanUnusable, useVlanStore } from '../stores/vlan-store';
import { RefreshAction } from '../ui/PageActions';

export function DevicesPage(): ReactElement {
  const { t } = useTranslation(['pages', 'common']);
  const { hasFeature, loading: licenseLoading } = useLicense();
  const { interfaces, selectedInterface, setSelectedInterface, stats, onRefresh } = useAppContext();
  const interfaceChoice = useInterfaceChoice(interfaces, setSelectedInterface, onRefresh);
  const vlan = useVlanStore();
  const vlanUnusable = isVlanUnusable(vlan);
  const client = useQueryClient();
  const devices = useQuery({
    queryKey: DEVICES_QUERY_KEY,
    queryFn: ({ signal }) => fetchDevices(signal),
    refetchOnMount: 'always',
  });
  const [dialog, setDialog] = useState<{ device?: Device } | null>(null);
  const [removing, setRemoving] = useState<Device | null>(null);
  const [pairing, setPairing] = useState<Device | null>(null);
  const [forgetting, setForgetting] = useState<Device | null>(null);
  const [probing, setProbing] = useState<string | null>(null);
  const [probes, setProbes] = useState<Record<string, DeviceProbe>>({});
  const [error, setError] = useState<ApiError | null>(null);

  const licensed = hasFeature(DEVICES_FEATURE);
  const list = devices.data?.devices ?? [];
  const full = devices.data !== undefined && list.length >= devices.data.limit;
  const running = stats.testStatus === 'running' || stats.testStatus === 'starting';
  const reload = (): Promise<void> => client.invalidateQueries({ queryKey: DEVICES_QUERY_KEY });
  const forgetProbe = (id: string): void => setProbes(({ [id]: _forgotten, ...others }) => others);

  const probe = async (device: Device): Promise<void> => {
    setError(null);
    forgetProbe(device.id);
    setProbing(device.id);
    try {
      const found = await probeDevice(device.id, selectedInterface, vlan);
      setProbes((known) => ({ ...known, [device.id]: found }));
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setProbing(null);
    }
  };
  const remove = async (device: Device): Promise<void> => {
    setRemoving(null);
    setError(null);
    try {
      await removeDevice(device.id);
    } catch (err) {
      setError(toActionError(err));
    }
    await reload();
  };

  const forget = async (device: Device): Promise<void> => {
    setForgetting(null);
    setError(null);
    try {
      await forgetPairing(device.id);
      forgetProbe(device.id);
    } catch (err) {
      setError(toActionError(err));
    }
    await reload();
  };

  // Why no device can be probed now, said once above the list.
  let probeBlocked: string | null = null;
  if (licensed && list.length > 0 && probing === null) {
    if (selectedInterface === '') {
      probeBlocked = t('common:runControls.noInterface');
    } else if (running) {
      probeBlocked = t('pages:devices.busy');
    } else if (vlanUnusable) {
      probeBlocked = t('common:runControls.badSettings');
    }
  }

  const add = (
    <Button
      variant="primary"
      size="sm"
      onClick={() => setDialog({})}
      disabled={!licensed || full || !devices.isSuccess}
      data-testid="device-add"
    >
      {t('pages:devices.add')}
    </Button>
  );

  return (
    <RoleGuard requires="test_master" moduleName={t('pages:devices.label')}>
      <RefreshAction
        onRefresh={() => {
          setError(null);
          onRefresh();
          void reload();
        }}
      />
      {devices.isPending ? (
        <PageLoader label={t('pages:devices.loading')} />
      ) : (
        <Card title={t('pages:devices.listTitle')} headerAction={add} data-testid="devices-card">
          <div className="stack">
            <p className="text-sm text-text-secondary">{t('pages:devices.what')}</p>
            {licensed || licenseLoading ? null : (
              <p className="text-sm text-text-secondary" data-testid="devices-need-pro">
                {t('pages:devices.needsPro')}
              </p>
            )}
            {full ? (
              <p className="text-sm text-text-secondary" data-testid="devices-full">
                {t('pages:devices.full', { count: devices.data?.limit })}
              </p>
            ) : null}
            {devices.error ? (
              <ActionErrorNotice
                error={toActionError(devices.error)}
                wrapperTestId="devices-error"
              />
            ) : null}
            {error ? (
              <div data-testid="devices-action-error">
                <StartErrorNotice
                  error={error}
                  interfaceName={selectedInterface}
                  onApproved={(name) => {
                    setError(null);
                    setSelectedInterface(name);
                    onRefresh();
                  }}
                />
              </div>
            ) : null}
            {licensed && list.length > 0 ? (
              <FormField label={t('common:accessibility.selectInterface')}>
                {(control) => (
                  <Select
                    {...control}
                    data-testid="interface-select"
                    value={selectedInterface}
                    onValueChange={interfaceChoice.choose}
                    placeholder={t('common:accessibility.selectInterface')}
                    options={interfaceChoice.options(interfaces)}
                  />
                )}
              </FormField>
            ) : null}
            {licensed && list.length > 0 ? (
              <div className="flex flex-wrap items-start gap-3">
                <VlanFields />
              </div>
            ) : null}
            {interfaceChoice.dialog}
            {probeBlocked ? (
              <p className="text-sm text-text-muted" data-testid="probe-blocked-reason">
                {probeBlocked}
              </p>
            ) : null}
            {devices.isSuccess && list.length === 0 ? (
              <EmptyState
                title={t('pages:devices.emptyTitle')}
                hint={t('pages:devices.emptyHint')}
              />
            ) : null}
            <ul className="divide-y divide-hairline" aria-label={t('pages:devices.listTitle')}>
              {list.map((device) => (
                <DeviceRow
                  key={device.id}
                  device={device}
                  probe={probes[device.id]}
                  probing={probing === device.id}
                  canProbe={
                    licensed &&
                    selectedInterface !== '' &&
                    !running &&
                    !vlanUnusable &&
                    probing === null
                  }
                  canEdit={licensed}
                  onProbe={() => void probe(device)}
                  onEdit={() => setDialog({ device })}
                  onPair={() => setPairing(device)}
                  onForget={() => setForgetting(device)}
                  onRemove={() => setRemoving(device)}
                />
              ))}
            </ul>
          </div>
        </Card>
      )}
      {dialog ? (
        <DeviceDialog
          {...dialog}
          onClose={() => setDialog(null)}
          onSaved={() => {
            // What a probe found belonged to the address before the change.
            if (dialog.device) forgetProbe(dialog.device.id);
            setDialog(null);
            setError(null);
            void reload();
          }}
        />
      ) : null}
      {pairing ? (
        <PairDeviceDialog
          device={pairing}
          onClose={() => setPairing(null)}
          onPaired={() => {
            // What a probe found was without this pairing.
            forgetProbe(pairing.id);
            setPairing(null);
            setError(null);
            void reload();
          }}
        />
      ) : null}
      <ConfirmDialog
        open={forgetting !== null}
        title={t('common:paired.forgetTitle', { name: forgetting?.name ?? '' })}
        message={t('common:paired.forgetNote')}
        confirmLabel={t('common:paired.forget')}
        cancelLabel={t('common:buttons.cancel')}
        closeLabel={t('common:buttons.close')}
        onCancel={() => setForgetting(null)}
        onConfirm={() => {
          if (forgetting) void forget(forgetting);
        }}
      />
      <ConfirmDialog
        open={removing !== null}
        title={t('pages:devices.removeTitle', { name: removing?.name ?? '' })}
        message={t('pages:devices.removeMessage')}
        confirmLabel={t('pages:devices.remove')}
        cancelLabel={t('common:buttons.cancel')}
        closeLabel={t('common:buttons.close')}
        onCancel={() => setRemoving(null)}
        onConfirm={() => {
          if (removing) void remove(removing);
        }}
      />
    </RoleGuard>
  );
}

const ANSWER_TONE: Record<DeviceProbe['answer'], StatusTone> = {
  answered: 'success',
  no_answer: 'warning',
  failed: 'error',
};

interface DeviceRowProps {
  device: Device;
  probe: DeviceProbe | undefined;
  probing: boolean;
  canProbe: boolean;
  canEdit: boolean;
  onProbe: () => void;
  onEdit: () => void;
  onPair: () => void;
  onForget: () => void;
  onRemove: () => void;
}

function DeviceRow({
  device,
  probe,
  probing,
  canProbe,
  canEdit,
  onProbe,
  onEdit,
  onPair,
  onForget,
  onRemove,
}: DeviceRowProps): ReactElement {
  const { t } = useTranslation(['pages', 'common']);
  const { name, pairing } = device;
  return (
    <li
      className="flex flex-wrap items-center gap-default py-2"
      data-testid={`device-row-${device.id}`}
    >
      <div className="min-w-0 flex-1 basis-60">
        <p className="break-words font-medium text-text-primary">{name}</p>
        <p className="figure text-sm text-text-muted">
          {device.address}:{device.port}
        </p>
        <PairingState pairing={pairing} />
        <div aria-live="polite">
          {probe ? <ProbeOutcome probe={probe} paired={device.pairing !== undefined} /> : null}
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          size="sm"
          onClick={onProbe}
          loading={probing}
          disabled={!canProbe}
          aria-label={t('devices.probeNamed', { name })}
          data-testid={`device-probe-${device.id}`}
        >
          {t('devices.probe')}
        </Button>
        {pairing ? (
          <Button
            size="sm"
            onClick={onForget}
            aria-label={t('common:paired.forgetNamed', { name })}
            data-testid={`device-forget-${device.id}`}
          >
            {t('common:paired.forget')}
          </Button>
        ) : null}
        {pairing === undefined || pairing.damaged ? (
          <Button
            size="sm"
            onClick={onPair}
            disabled={!canEdit}
            aria-label={t('common:paired.pairNamed', { name })}
            data-testid={`device-pair-${device.id}`}
          >
            {t('common:paired.pair')}
          </Button>
        ) : null}
        <Button
          size="sm"
          onClick={onEdit}
          disabled={!canEdit}
          aria-label={t('devices.editNamed', { name })}
          data-testid={`device-edit-${device.id}`}
        >
          {t('devices.edit')}
        </Button>
        <Button
          size="sm"
          variant="destructive"
          onClick={onRemove}
          aria-label={t('devices.removeNamed', { name })}
          data-testid={`device-remove-${device.id}`}
        >
          {t('devices.remove')}
        </Button>
      </div>
    </li>
  );
}

function ProbeOutcome({ probe, paired }: { probe: DeviceProbe; paired: boolean }): ReactElement {
  const { t } = useTranslation('pages');
  const locale = useLocale();
  const vlan = probe.vlanId;
  const labels: Record<DeviceProbe['answer'], string> =
    vlan === undefined
      ? {
          answered: probe.fingerprint ? t('devices.answeredPaired') : t('devices.answered'),
          no_answer: t('devices.noAnswer'),
          failed: t('devices.probeFailed'),
        }
      : {
          answered: probe.fingerprint
            ? t('devices.answeredPairedVlan', { vlan })
            : t('devices.answeredVlan', { vlan }),
          no_answer: t('devices.noAnswerVlan', { vlan }),
          failed: t('devices.probeFailed'),
        };
  const silent = probe.answer === 'no_answer' && probe.failure && probe.failure.code !== 'no_route';
  let detail: string;
  // Nothing is sent to a paired device whose reflector could not be asked who it is.
  if (probe.answer === 'answered') {
    detail = t('devices.returned', { received: probe.framesReceived, sent: probe.framesSent });
    if (probe.rttAvgUs !== undefined) {
      const ms = (probe.rttAvgUs / 1000).toLocaleString(locale, { maximumFractionDigits: 3 });
      detail += ` · ${t('devices.roundTrip', { ms })}`;
    }
    // A cause without a code is the operating system's own, such as no route.
  } else if (silent && !(paired && probe.framesSent === 0)) {
    detail =
      vlan === undefined ? t('devices.noAnswerHint') : t('devices.noAnswerVlanHint', { vlan });
  } else {
    const { message, hint } = failureText(probe.failure, probe);
    detail = [message, hint].filter(Boolean).join(' ');
  }
  return (
    <div className="mt-1 flex flex-wrap items-center gap-2" data-testid="device-probe-result">
      <StatusPill tone={ANSWER_TONE[probe.answer]} label={labels[probe.answer]} />
      <span className="text-sm text-text-secondary">{detail}</span>
    </div>
  );
}
