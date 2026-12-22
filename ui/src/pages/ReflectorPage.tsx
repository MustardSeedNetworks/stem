/**
 * ReflectorPage — full Reflector control surface.
 *
 * After the #66 redesign this page owns the controls that used to
 * live in the legacy App.tsx top bar: interface picker (with the
 * usable-filter toggle), profile picker (NetAlly / MSN / All /
 * Custom), Start/Stop buttons, live counters, and the selected
 * interface detail card.
 *
 * Wraps everything in a RoleGuard so a Test-Master stem prompts the
 * operator to switch roles before using the reflector.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import { type RollupState, StatusRollup } from '@mustardseednetworks/ui-shared/StatusRollup';
import { Tooltip } from '@mustardseednetworks/ui-shared/Tooltip';
import { Activity, Clock, Gauge, Play, Square } from 'lucide-react';
import type { ReactElement, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { HeaderInterfaceSelector } from '../components/HeaderInterfaceSelector';
import { HostReadinessCard } from '../components/HostReadinessCard';
import { PacketPathLine } from '../components/PacketPathLine';
import { ReflectorAutostart } from '../components/ReflectorAutostart';
import { ReflectorPairing } from '../components/ReflectorPairing';
import { RoleGuard } from '../components/RoleGuard';
import { StartErrorNotice } from '../components/StartErrorNotice';
import { StopOutcomeMessage } from '../components/StopOutcomeMessage';
import { ReflectorSection } from '../components/settings/ReflectorSection';
import { useAppContext } from '../contexts/AppContext';
import { useRole } from '../contexts/RoleContext';
import { useCapabilities } from '../hooks/useCapabilities';
import { formatUptime } from '../lib/formatUptime';
import type { InterfaceInfo, PacketPath, Stats } from '../types/api';
import { RefreshAction } from '../ui/PageActions';

function formatNumber(num: number): string {
  if (num >= 1e9) {
    return `${(num / 1e9).toFixed(2)}B`;
  }
  if (num >= 1e6) {
    return `${(num / 1e6).toFixed(2)}M`;
  }
  if (num >= 1e3) {
    return `${(num / 1e3).toFixed(2)}K`;
  }
  return num.toString();
}

interface StatsCardProps {
  icon: React.ReactNode;
  title: string;
  value: string;
  subvalue: string;
  testId: string;
}

function StatsCard({ icon, title, value, subvalue, testId }: StatsCardProps): ReactElement {
  return (
    <Card data-testid={testId}>
      <p className="flex items-center gap-2 text-sm font-medium text-text-secondary">
        {icon}
        {title}
      </p>
      <p className="figure mt-2 text-2xl font-bold text-text-primary">{value}</p>
      <p className="text-xs text-text-muted">{subvalue}</p>
    </Card>
  );
}

interface InterfaceDetailsProps {
  iface: InterfaceInfo;
  /** The running reflector's packet path; the daemon sends none while it is stopped. */
  packetPath: PacketPath | undefined;
}

function InterfaceDetails({ iface, packetPath }: InterfaceDetailsProps): ReactElement {
  const { t } = useTranslation('common');
  const facts: { label: string; value: ReactNode; mono?: boolean }[] = [
    { label: t('labels.name'), value: iface.name },
    { label: 'MAC', value: iface.mac, mono: true },
    { label: t('labels.speed'), value: `${iface.speed} Mbps / ${iface.duplex}` },
    { label: t('labels.driver'), value: iface.driver },
    {
      label: t('labels.state'),
      value: <StatusPill tone={iface.state === 'up' ? 'success' : 'error'} label={iface.state} />,
    },
    { label: t('labels.xdpSupport'), value: iface.xdp ? t('labels.yes') : t('labels.no') },
    { label: t('labels.score'), value: iface.score },
  ];
  return (
    <Card title={t('labels.interfaceDetails')}>
      <dl className="grid grid-cols-2 gap-4 text-sm md:grid-cols-4">
        {facts.map((fact) => (
          <div key={fact.label}>
            <dt className="text-text-muted">{fact.label}</dt>
            <dd className={fact.mono ? 'font-mono' : 'font-medium'}>{fact.value}</dd>
          </div>
        ))}
      </dl>
      {packetPath ? (
        <div className="mt-4">
          <PacketPathLine path={packetPath} />
        </div>
      ) : null}
    </Card>
  );
}

interface PlatformBannerProps {
  reason: string;
  /** False once the operator already holds the role the banner would offer. */
  offerSwitch: boolean;
  onSwitchToTestMaster: () => void;
}

// Surfaces when the backend reports reflector.supported=false (macOS / Windows
// builds ship without the CGO + Linux dataplane). Splits the rendering out of
// the main page function to keep its complexity below the Biome ceiling.
function PlatformBanner({
  reason,
  offerSwitch,
  onSwitchToTestMaster,
}: PlatformBannerProps): ReactElement {
  const { t } = useTranslation();
  return (
    <div data-testid="reflector-platform-banner">
      <Alert tone="warning" className="flex-wrap">
        <div className="flex flex-1 flex-wrap items-center gap-default">
          <span className="flex-1 min-w-[16rem]">
            <strong className="font-semibold">{t('role.platform.bannerTitle')}</strong>{' '}
            {t('role.platform.bannerBody')}
            {offerSwitch ? ` ${t('role.platform.bannerSwitchHint')}` : null}
            {reason ? <span className="ml-tight opacity-80">({reason})</span> : null}
          </span>
          {offerSwitch ? (
            <Button variant="secondary" size="sm" onClick={onSwitchToTestMaster}>
              {t('role.platform.switchToTestMaster')}
            </Button>
          ) : null}
        </div>
      </Alert>
    </div>
  );
}

interface RunningStatusProps {
  testStatus: Stats['testStatus'];
}

// Inline status pills (running / cancelled / error) rendered to the right
// of the start/stop controls. Extracted to keep ReflectorPage simple.
function RunningStatus({ testStatus }: RunningStatusProps): ReactElement | null {
  const { t } = useTranslation();
  const running = testStatus === 'running' || testStatus === 'starting';

  if (running) {
    return (
      <StatusPill
        tone="success"
        label={testStatus === 'starting' ? t('status.starting') : t('status.running')}
      />
    );
  }
  if (testStatus === 'cancelled') {
    return <StatusPill tone="warning" label={t('status.stopped')} />;
  }
  if (testStatus === 'error') {
    return (
      <span role="alert">
        <StatusPill tone="error" label={t('status.error')} />
      </span>
    );
  }
  return null;
}

interface StartButtonProps {
  /** Why start is unavailable on this platform, or null when it is available. */
  disabledReason: string | null;
  onStart: () => void;
  starting: boolean;
  /** No interface picked yet. */
  disabled: boolean;
}

function StartButton({
  disabledReason,
  onStart,
  starting,
  disabled,
}: StartButtonProps): ReactElement {
  const { t } = useTranslation();
  const button = (
    <Button
      variant="primary"
      onClick={onStart}
      loading={starting}
      disabled={disabled || disabledReason !== null}
      icon={<Play className="h-4 w-4" aria-hidden="true" />}
      data-testid="reflector-start-button"
    >
      {starting ? t('status.starting') : t('reflector.startButton')}
    </Button>
  );
  return disabledReason ? <Tooltip text={disabledReason}>{button}</Tooltip> : button;
}

export function ReflectorPage(): ReactElement {
  const { t } = useTranslation();
  const {
    interfaces,
    selectedInterface,
    setSelectedInterface,
    stats,
    reflectorProfile,
    setReflectorProfile,
    onRefresh,
    onStartReflector,
    onStopReflector,
    isStartingReflector,
    reflectorStopOutcome,
    reflectorStartError,
  } = useAppContext();
  const capabilities = useCapabilities();
  const { role, setRole } = useRole();

  const selectedIface = interfaces.find((i) => i.name === selectedInterface);
  const reflectorRunning = stats.testStatus === 'running' || stats.testStatus === 'starting';
  const isStoppingReflector = reflectorStopOutcome.kind === 'stopping';
  const { supported: reflectorSupported, reason: platformReasonRaw } = capabilities.reflector;
  const platformReason = platformReasonRaw ?? '';
  const unsupportedTooltip = t('role.platform.startDisabledTooltip');

  /* The platform check is the honest "unknown": on macOS and Windows the
     reflector dataplane does not exist, so its counters are not zero, they are
     unmeasurable. An error is crit, a cancelled run is degraded, and idle is
     neutral, never green: an idle reflector has no data to call healthy. */
  const rollupState: RollupState = !reflectorSupported
    ? 'unknown'
    : stats.testStatus === 'error'
      ? 'crit'
      : stats.testStatus === 'cancelled'
        ? 'warn'
        : reflectorRunning
          ? 'ok'
          : 'idle';

  const rollupHeadline = !reflectorSupported
    ? t('reflector.unsupported')
    : stats.testStatus === 'error'
      ? stats.errorMessage || t('reflector.stoppedWithError')
      : stats.testStatus === 'cancelled'
        ? t('reflector.runCancelled')
        : reflectorRunning
          ? t('reflector.reflectingOn', {
              interface: selectedInterface || t('reflector.selectedInterfaceFallback'),
            })
          : t('reflector.idle');

  const rollupBody = !reflectorSupported
    ? platformReason || unsupportedTooltip
    : stats.testStatus === 'error' && stats.errorHint
      ? stats.errorHint
      : reflectorRunning
        ? undefined
        : t('reflector.idleBody');

  const handleSwitchToTestMaster = (): void => {
    setRole('test_master');
  };

  return (
    <>
      <RefreshAction onRefresh={onRefresh} title={t('tooltips.chrome.refresh')} />
      {/* Live run opens with the rollup, not with stat cards: the first
        question on this page is whether the run is healthy, and four numbers
        in a row do not answer it. */}
      <StatusRollup
        state={rollupState}
        stateLabels={{
          ok: t('statusRollup.allClear'),
          idle: t('statusRollup.idle'),
          warn: t('statusRollup.degraded'),
          crit: t('statusRollup.critical'),
          unknown: t('statusRollup.noData'),
        }}
        headline={rollupHeadline}
        body={rollupBody}
        figures={[
          { label: t('reflector.figures.received'), value: formatNumber(stats.packetsReceived) },
          { label: t('reflector.figures.sent'), value: formatNumber(stats.packetsSent) },
          {
            label: t('reflector.figures.rate'),
            value: `${formatNumber(stats.currentPps)} ${t('units.pps')}`,
          },
        ]}
      />

      {/* The platform banner is the more specific of the two: where there is no
        dataplane, "switch to Reflector" is advice the operator cannot act on. */}
      <RoleGuard requires="reflector" superseded={!reflectorSupported}>
        {!reflectorSupported ? (
          <PlatformBanner
            reason={platformReason}
            offerSwitch={role !== 'test_master'}
            onSwitchToTestMaster={handleSwitchToTestMaster}
          />
        ) : null}

        {/* Control row: interface picker + start/stop + status */}
        <div className="flex flex-wrap items-start gap-default">
          <HeaderInterfaceSelector
            interfaces={interfaces}
            selectedInterface={selectedInterface}
            onSelectInterface={setSelectedInterface}
            onRefresh={onRefresh}
            action={
              reflectorRunning ? (
                <Button
                  onClick={onStopReflector}
                  variant="secondary"
                  loading={isStoppingReflector}
                  icon={<Square className="h-4 w-4" aria-hidden="true" />}
                  data-testid="reflector-stop-button"
                >
                  {isStoppingReflector ? t('status.stopping') : t('reflector.stopButton')}
                </Button>
              ) : (
                <StartButton
                  disabledReason={!reflectorSupported ? unsupportedTooltip : null}
                  onStart={onStartReflector}
                  starting={isStartingReflector}
                  disabled={!selectedInterface}
                />
              )
            }
          />

          <StopOutcomeMessage outcome={reflectorStopOutcome} />

          {reflectorStartError ? (
            <div className="w-full basis-full" data-testid="reflector-start-error">
              <StartErrorNotice
                error={reflectorStartError}
                interfaceName={selectedInterface}
                onApproved={(name) => {
                  setSelectedInterface(name);
                  onRefresh();
                }}
              />
            </div>
          ) : null}

          <div
            className="flex items-center gap-default ml-auto"
            aria-live="polite"
            aria-atomic="true"
          >
            <RunningStatus testStatus={stats.testStatus} />
          </div>
        </div>

        <ReflectorAutostart
          supported={reflectorSupported}
          interfaceName={selectedInterface}
          profile={reflectorProfile}
          onApproved={(name) => {
            setSelectedInterface(name);
            onRefresh();
          }}
        />

        <ReflectorPairing supported={reflectorSupported} />

        {/* Stats grid */}
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-4">
          <StatsCard
            icon={<Activity className="w-4 h-4" />}
            title={t('reflector.stats.packetsReceived')}
            value={formatNumber(stats.packetsReceived)}
            subvalue={`${formatNumber(stats.bytesReceived)} ${t('units.bytes')}`}
            testId="stats-packets-received"
          />
          <StatsCard
            icon={<Activity className="w-4 h-4" />}
            title={t('reflector.stats.packetsSent')}
            value={formatNumber(stats.packetsSent)}
            subvalue={`${formatNumber(stats.bytesSent)} ${t('units.bytes')}`}
            testId="stats-packets-sent"
          />
          <StatsCard
            icon={<Gauge className="w-4 h-4" />}
            title={t('reflector.stats.currentRate')}
            value={`${formatNumber(stats.currentPps)} ${t('units.pps')}`}
            subvalue={`${stats.currentMbps.toFixed(2)} ${t('units.mbps')}`}
            testId="stats-current-rate"
          />
          <StatsCard
            icon={<Clock className="w-4 h-4" />}
            title={t('reflector.stats.uptime')}
            value={formatUptime(stats.uptime)}
            subvalue={`${t('reflector.stats.statusLabel')} ${t(`status.${stats.testStatus}`)}`}
            testId="stats-uptime"
          />
        </div>

        {/* Interface details */}
        {selectedIface ? (
          <InterfaceDetails iface={selectedIface} packetPath={stats.reflectorPacketPath} />
        ) : null}

        <HostReadinessCard />

        {/* Reflector profile picker (moved out of Settings drawer) */}
        <ReflectorSection profile={reflectorProfile} onProfileChange={setReflectorProfile} />
      </RoleGuard>
    </>
  );
}

export default ReflectorPage;
