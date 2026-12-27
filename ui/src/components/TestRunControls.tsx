/**
 * TestRunControls — the run controls, on the page that runs the test.
 *
 * Owner decision 2026-09-15 (fleet): the shell is the rail plus the page
 * header, and nothing else sits above the page. Stem carried a second bar
 * under the header on every route — interface, peer host, peer port, Start /
 * Stop, the live status and the progress bar — so a Test Master configuring
 * one module was looking at the run controls of all of them, and the History
 * and Security pages carried a Start button that had nothing to do with them.
 *
 * This renders directly under the page header of the five test pages, from
 * `testGroups` in the page registry. Start runs only the ticked tests in this
 * page's groups: the selection is one list across the pages, and Run on one
 * page must not also start what is ticked on another. The Reflector page keeps
 * its own Start / Stop: it runs `reflect`.
 *
 * The control ids are the ones the E2E suite has always used — the controls
 * moved, they were not replaced.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Select } from '@mustardseednetworks/ui-shared/Select';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import { Play, Square } from 'lucide-react';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { useAppContext } from '../contexts/AppContext';
import { useRole } from '../contexts/RoleContext';
import { testsWithoutFrameSize } from '../forms/frameMix';
import { anyUses } from '../forms/testSettings';
import { useInterfaceChoice } from '../hooks/useInterfaceChoice';
import { asksTooMuch } from '../lib/linkLimits';
import { type TestGroup, testsInGroups } from '../lib/testGroups';
import { isDscpUnusable, useDscpStore } from '../stores/dscp-store';
import { useFormSettingsStore } from '../stores/form-settings-store';
import { isVlanUnusable, useIsTagged, useVlanStore } from '../stores/vlan-store';
import { RefreshAction } from '../ui/PageActions';
import { DscpField, DscpNote } from './DscpField';
import { LinkSpeedField } from './LinkSpeedField';
import { StartErrorNotice } from './StartErrorNotice';
import { StopOutcomeMessage } from './StopOutcomeMessage';
import { TestProgressBar } from './TestProgressBar';
import { VlanFields, VlanNote } from './VlanFields';

interface TestRunControlsProps {
  /** The standards this page owns; Start runs the selected tests in them. */
  groups: readonly TestGroup[];
}

export function TestRunControls({ groups }: TestRunControlsProps): ReactElement | null {
  const { t } = useTranslation('common');
  const { role } = useRole();
  const {
    interfaces,
    selectedInterface,
    setSelectedInterface,
    peer,
    setPeer,
    peerPort,
    setPeerPort,
    stats,
    isStartingTest,
    stopOutcome,
    testStartError,
    onStartTest,
    onStopTest,
    testProgress,
    onRefresh,
    selectedTests,
    rfc2544Config,
    y1564Config,
    pathCheckConfig,
    rfc6349Config,
    twoWayConfig,
    trafficGenConfig,
    probeConfig,
  } = useAppContext();
  const settingsUnusable = useFormSettingsStore((state) => state.unusable.size > 0);
  const vlanUnusable = useVlanStore(isVlanUnusable);
  const dscpUnusable = useDscpStore(({ value }) => isDscpUnusable(value));
  const tagged = useIsTagged();
  const interfaceChoice = useInterfaceChoice(interfaces, setSelectedInterface, onRefresh);

  // A Reflector-role stem runs nothing from a test page — RoleGuard already
  // tells it so, and a disabled run row underneath would say it twice.
  if (role !== 'test_master') {
    return null;
  }

  const isStopping = stopOutcome.kind === 'stopping';
  const isRunning = stats.testStatus === 'running' || stats.testStatus === 'starting';

  const tests = testsInGroups(groups, selectedTests);
  const marksUnusable =
    (anyUses(tests, 'vlanId') && vlanUnusable) || (anyUses(tests, 'dscp') && dscpUnusable);
  // What keeps Run disabled once a test is ticked, so a disabled Run says why.
  const chosen = interfaces.find((iface) => iface.name === selectedInterface);
  let blockedReason: string | null = null;
  if (!selectedInterface) {
    blockedReason = t('runControls.noInterface');
  } else if (chosen !== undefined && chosen.linkSpeed === undefined) {
    blockedReason = t('runControls.noLinkSpeed');
  } else if (!peer.trim()) {
    blockedReason = t('runControls.noPeer');
  } else if (peerPort < 1 || peerPort > 65535) {
    blockedReason = t('runControls.badPort');
  } else if (
    testsWithoutFrameSize(tests, { rfc2544: rfc2544Config, y1564: y1564Config }).length > 0
  ) {
    blockedReason = t('runControls.noFrameSize');
  } else if (settingsUnusable || marksUnusable) {
    blockedReason = t('runControls.badSettings');
  } else if (
    chosen?.linkSpeed !== undefined &&
    asksTooMuch(
      tests,
      {
        y1564: y1564Config,
        pathCheck: pathCheckConfig,
        rfc6349: rfc6349Config,
        twoWay: twoWayConfig,
        trafficGen: trafficGenConfig,
        probe: probeConfig,
      },
      chosen.linkSpeed,
      tagged,
    )
  ) {
    blockedReason = t('runControls.aboveLink');
  }
  const startBlocked = tests.length === 0 || blockedReason !== null || isStartingTest;

  return (
    <div className="stack-sm mb-content" data-testid="test-run-controls">
      <RefreshAction onRefresh={onRefresh} title={t('tooltips.chrome.refresh')} />
      {chosen ? <LinkSpeedField key={chosen.name} iface={chosen} onChanged={onRefresh} /> : null}
      <div className="flex flex-wrap items-end gap-3">
        <div className="w-52 max-w-full">
          <FormField label={t('accessibility.selectInterface')}>
            {(control) => (
              <Select
                {...control}
                data-testid="interface-select"
                value={selectedInterface}
                onValueChange={interfaceChoice.choose}
                placeholder={t('accessibility.selectInterface')}
                options={interfaceChoice.options(interfaces)}
              />
            )}
          </FormField>
          {interfaceChoice.dialog}
        </div>

        <div className="w-52 max-w-full">
          <FormField label={t('accessibility.peerHost')}>
            {(control) => (
              <Input
                {...control}
                data-testid="peer-input"
                value={peer}
                onChange={(e: React.ChangeEvent<HTMLInputElement>): void => setPeer(e.target.value)}
              />
            )}
          </FormField>
        </div>
        {/* Wide enough that "Reflector UDP port" (and its Spanish) stays on one line. */}
        <div className="w-44 max-w-full">
          <FormField label={t('accessibility.peerPort')}>
            {(control) => (
              <Input
                {...control}
                data-testid="peer-port-input"
                type="number"
                min={1}
                max={65535}
                value={peerPort}
                onChange={(e: React.ChangeEvent<HTMLInputElement>): void =>
                  setPeerPort(Number(e.target.value))
                }
              />
            )}
          </FormField>
        </div>

        {isRunning ? (
          <Button
            data-testid="stop-test-button"
            onClick={onStopTest}
            variant="secondary"
            loading={isStopping}
            icon={<Square className="h-4 w-4" aria-hidden="true" />}
          >
            {isStopping ? t('status.stopping') : t('buttons.stopTest')}
          </Button>
        ) : (
          <Button
            data-testid="start-test-button"
            variant="primary"
            onClick={(): void => onStartTest(tests)}
            disabled={startBlocked}
            loading={isStartingTest}
            icon={<Play className="h-4 w-4" aria-hidden="true" />}
          >
            {isStartingTest ? t('status.starting') : t('buttons.runTest')}
          </Button>
        )}

        {!isRunning && tests.length === 0 ? (
          <p className="text-sm text-text-muted" data-testid="run-none-selected">
            {t('runControls.noneSelected')}
          </p>
        ) : null}

        {!isRunning && tests.length > 0 && blockedReason !== null ? (
          <p className="text-sm text-text-muted" data-testid="run-blocked-reason">
            {blockedReason}
          </p>
        ) : null}

        <StopOutcomeMessage outcome={stopOutcome} />

        {testStartError ? (
          <div className="w-full basis-full" data-testid="test-start-error">
            <StartErrorNotice
              error={testStartError}
              interfaceName={selectedInterface}
              onApproved={(name) => {
                setSelectedInterface(name);
                onRefresh();
              }}
            />
          </div>
        ) : null}

        <div className="ml-auto flex items-center gap-3" aria-live="polite" aria-atomic="true">
          {isRunning ? (
            <StatusPill
              tone="success"
              label={
                stats.testStatus === 'starting'
                  ? t('status.testStarting', { test: stats.currentTest || role })
                  : t('status.testRunning', { test: stats.currentTest || role })
              }
            />
          ) : null}
          {stats.testStatus === 'completed' ? (
            <StatusPill
              tone="info"
              label={t('status.testCompleted', { test: stats.currentTest })}
            />
          ) : null}
          {stats.testStatus === 'error' ? (
            <span role="alert">
              <StatusPill
                tone="error"
                label={t('status.testError', { test: stats.currentTest || t('status.failed') })}
              />
            </span>
          ) : null}
          {stats.testStatus === 'cancelled' ? (
            <StatusPill
              tone="warning"
              label={t('status.testStopped', { test: stats.currentTest })}
            />
          ) : null}
        </div>
      </div>

      {/* Always there: a row that came with a tick would move the page under the pointer. */}
      <div className="flex flex-wrap items-start gap-3">
        <VlanFields />
        <DscpField />
        <VlanNote tests={tests} />
        <DscpNote tests={tests} />
      </div>

      <TestProgressBar progress={testProgress} />
    </div>
  );
}
