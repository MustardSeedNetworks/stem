/**
 * Plans a campaign: which devices, from which interface, and when. The tests
 * are the ones ticked on the Tests pages, with the settings chosen there, so a
 * campaign runs exactly what Run would.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { Checkbox } from '@mustardseednetworks/ui-shared/Checkbox';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { RadioGroup } from '@mustardseednetworks/ui-shared/RadioGroup';
import { Select } from '@mustardseednetworks/ui-shared/Select';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useAppContext } from '../../contexts/AppContext';
import { testsWithoutFrameSize } from '../../forms/frameMix';
import { anyUses } from '../../forms/testSettings';
import { useInterfaceChoice } from '../../hooks/useInterfaceChoice';
import { buildTestConfig } from '../../hooks/useTestExecution';
import { type ApiError, toActionError } from '../../lib/apiError';
import { type Campaign, startCampaign } from '../../lib/campaigns';
import type { Device } from '../../lib/devices';
import { asksTooMuch } from '../../lib/linkLimits';
import { needsPairing } from '../../lib/pairing';
import { useTestName } from '../../lib/useTestName';
import { isDscpUnusable, useDscpStore } from '../../stores/dscp-store';
import { useFormSettingsStore } from '../../stores/form-settings-store';
import { isVlanUnusable, useIsTagged, useVlanStore } from '../../stores/vlan-store';
import { DscpField, DscpNote } from '../DscpField';
import { LinkSpeedField } from '../LinkSpeedField';
import { StartErrorNotice } from '../StartErrorNotice';
import { VlanFields, VlanNote } from '../VlanFields';

const linkClass =
  'inline-flex min-h-11 items-center text-sm text-brand-primary-strong underline underline-offset-2';

interface NewCampaignProps {
  devices: Device[];
  /** Without a Pro licence the form is there to read, not to start. */
  licensed: boolean;
  onStarted: (campaign: Campaign) => void;
}

export function NewCampaign({ devices, licensed, onStarted }: NewCampaignProps): ReactElement {
  const { t } = useTranslation(['pages', 'common']);
  const app = useAppContext();
  const { interfaces, selectedInterface, setSelectedInterface, selectedTests, stats } = app;
  const interfaceChoice = useInterfaceChoice(interfaces, setSelectedInterface, app.onRefresh);
  const settingsUnusable = useFormSettingsStore((state) => state.unusable.size > 0);
  const vlan = useVlanStore();
  const dscp = useDscpStore((state) => state.value);
  const tagged = useIsTagged();
  const locale = useLocale();
  const testName = useTestName();
  const [chosen, setChosen] = useState<readonly string[]>([]);
  const [when, setWhen] = useState<'now' | 'later'>('now');
  const [startAt, setStartAt] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  // In the order of the list, and without a device removed since it was ticked.
  const deviceIds = devices.map((d) => d.id).filter((id) => chosen.includes(id));
  const all = deviceIds.length === devices.length;
  const running = stats.testStatus === 'running' || stats.testStatus === 'starting';
  const paired = needsPairing(selectedTests);
  const unpaired = devices.filter((d) => deviceIds.includes(d.id) && !d.pairing?.fingerprint);
  const sender = interfaces.find((iface) => iface.name === selectedInterface);
  const startTime = new Date(startAt);
  const startTimeMissing = Number.isNaN(startTime.getTime());

  const configs = {
    rfc2544: app.rfc2544Config,
    rfc2889: app.rfc2889Config,
    pathCheck: app.pathCheckConfig,
    y1564: app.y1564Config,
    rfc6349: app.rfc6349Config,
    twoWay: app.twoWayConfig,
    probe: app.probeConfig,
    tsn: app.tsnConfig,
    trafficGen: app.trafficGenConfig,
    vlan,
    dscp,
  };

  const marksUnusable =
    (anyUses(selectedTests, 'vlanId') && isVlanUnusable(vlan)) ||
    (anyUses(selectedTests, 'dscp') && isDscpUnusable(dscp));
  let blocked: string | null = null;
  if (deviceIds.length === 0) {
    blocked = t('pages:campaigns.needsDevice');
  } else if (selectedTests.length === 0) {
    blocked = t('pages:campaigns.needsTest');
  } else if (paired && unpaired.length > 0) {
    blocked = t('pages:campaigns.needsPairedDevices', {
      devices: unpaired.map((d) => d.name).join(', '),
    });
  } else if (selectedInterface === '') {
    blocked = t('common:runControls.noInterface');
  } else if (sender !== undefined && sender.linkSpeed === undefined) {
    blocked = t('common:runControls.noLinkSpeed');
  } else if (
    testsWithoutFrameSize(selectedTests, { rfc2544: app.rfc2544Config, y1564: app.y1564Config })
      .length > 0
  ) {
    blocked = t('common:runControls.noFrameSize');
  } else if (settingsUnusable || marksUnusable) {
    blocked = t('common:runControls.badSettings');
  } else if (
    sender?.linkSpeed !== undefined &&
    asksTooMuch(selectedTests, configs, sender.linkSpeed, tagged)
  ) {
    blocked = t('common:runControls.aboveLink');
  } else if (when === 'later' && startTimeMissing) {
    blocked = t('pages:campaigns.needsTime');
  } else if (when === 'now' && running) {
    blocked = t('pages:campaigns.busy');
  }

  const start = async (): Promise<void> => {
    setBusy(true);
    setError(null);
    try {
      const campaign = await startCampaign({
        deviceIds,
        interface: selectedInterface,
        tests: selectedTests.map((testType) => ({
          testType,
          config: buildTestConfig(testType, configs),
        })),
        ...(when === 'later' ? { startAt: startTime.toISOString() } : {}),
      });
      setChosen([]);
      setWhen('now');
      setStartAt('');
      onStarted(campaign);
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setBusy(false);
    }
  };

  if (devices.length === 0) {
    return (
      <Card title={t('pages:campaigns.newTitle')} data-testid="campaign-new">
        <p className="text-sm text-text-secondary">{t('pages:campaigns.noDevices')}</p>
        <Link to="/devices" className={linkClass} data-testid="campaign-add-devices">
          {t('pages:campaigns.addDevices')}
        </Link>
      </Card>
    );
  }

  return (
    <Card title={t('pages:campaigns.newTitle')} data-testid="campaign-new">
      <div className="stack-sm mb-content">
        <p className="text-sm text-text-secondary">{t('pages:campaigns.what')}</p>
        {/* Outside the form: it has one of its own. */}
        {sender ? (
          <LinkSpeedField key={sender.name} iface={sender} onChanged={app.onRefresh} />
        ) : null}
      </div>
      <form
        className="stack-lg"
        onSubmit={(event) => {
          event.preventDefault();
          void start();
        }}
      >
        <FormField group label={t('pages:campaigns.devices')}>
          <div className="stack-sm">
            {devices.length > 1 ? (
              <Checkbox
                checked={all}
                onChange={(checked) => setChosen(checked ? devices.map((d) => d.id) : [])}
                label={t('pages:campaigns.allDevices', { count: devices.length })}
                disabled={busy}
                data-testid="campaign-all-devices"
              />
            ) : null}
            {devices.map((device) => (
              <Checkbox
                key={device.id}
                checked={chosen.includes(device.id)}
                onChange={(checked) =>
                  setChosen((ids) =>
                    checked ? [...ids, device.id] : ids.filter((id) => id !== device.id),
                  )
                }
                label={device.name}
                description={`${device.address}:${device.port}`}
                disabled={busy}
                data-testid={`campaign-device-${device.id}`}
              />
            ))}
          </div>
        </FormField>
        <div data-testid="campaign-tests">
          <p className="text-sm font-medium text-text-primary">{t('pages:campaigns.tests')}</p>
          <ul className="list-inside list-disc text-sm text-text-secondary">
            {selectedTests.map((testType) => (
              <li key={testType}>{testName(testType)}</li>
            ))}
          </ul>
          <p className="text-sm text-text-muted">{t('pages:campaigns.testsHint')}</p>
          <Link
            to={paired ? '/tests/certify' : '/tests/benchmark'}
            className={linkClass}
            data-testid="campaign-change-tests"
          >
            {t('pages:campaigns.changeTests')}
          </Link>
        </div>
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
        <div className="flex flex-wrap items-start gap-3">
          <VlanFields />
          <DscpField />
          <VlanNote tests={selectedTests} />
          <DscpNote tests={selectedTests} />
        </div>
        <RadioGroup
          name="campaign-when"
          label={t('pages:campaigns.when')}
          value={when}
          onValueChange={(value) => setWhen(value === 'later' ? 'later' : 'now')}
          disabled={busy}
          options={[
            { value: 'now', label: t('pages:campaigns.now'), 'data-testid': 'campaign-now' },
            {
              value: 'later',
              label: t('pages:campaigns.later'),
              description: t('pages:campaigns.laterHint'),
              'data-testid': 'campaign-later',
            },
          ]}
        />
        {when === 'later' ? (
          <FormField
            label={t('pages:campaigns.startAt')}
            hint={t('pages:campaigns.startAtHint', {
              zone: Intl.DateTimeFormat(locale).resolvedOptions().timeZone,
            })}
            {...(error?.field === 'startAt' ? { error: error.message } : {})}
          >
            {(control) => (
              <Input
                {...control}
                type="datetime-local"
                value={startAt}
                disabled={busy}
                onChange={(event) => setStartAt(event.target.value)}
                data-testid="campaign-start-at"
              />
            )}
          </FormField>
        ) : null}
        <div className="flex flex-wrap items-center gap-3">
          <Button
            type="submit"
            variant="primary"
            loading={busy}
            disabled={!licensed || blocked !== null}
            data-testid="campaign-start"
          >
            {when === 'later' ? t('pages:campaigns.schedule') : t('pages:campaigns.start')}
          </Button>
          {licensed && blocked !== null ? (
            <p className="text-sm text-text-muted" data-testid="campaign-blocked-reason">
              {blocked}
            </p>
          ) : null}
        </div>
      </form>
      {/* Outside the form: both can open a dialog with a form of its own. */}
      {interfaceChoice.dialog}
      {error && error.field !== 'startAt' ? (
        <div className="mt-3" data-testid="campaign-start-error">
          <StartErrorNotice
            error={error}
            interfaceName={selectedInterface}
            onApproved={(name) => {
              setError(null);
              setSelectedInterface(name);
              app.onRefresh();
            }}
          />
        </div>
      ) : null}
    </Card>
  );
}
