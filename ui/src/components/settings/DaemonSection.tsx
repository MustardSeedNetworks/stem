/**
 * DaemonSection — the Settings tab that says which daemon this UI is talking
 * to: the build it runs (/__version) and how long it has been up (the stats
 * poll the shell already makes), restarts it (RestartStem), and offers Trust
 * this certificate for the browser's own computer. Interfaces lists the host's
 * interfaces and approves one for test traffic. Health shows the readiness
 * checks and downloads a support bundle; Reports shows the key that signs PDF
 * reports; Backup saves and restores the settings.
 */

import { Card } from '@mustardseednetworks/ui-shared/Card';
import { useBuildVersion } from '@mustardseednetworks/ui-shared/useBuildVersion';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { useAppContext } from '../../contexts/AppContext';
import { formatUptime } from '../../lib/formatUptime';
import { TrustCertificate } from '../TrustCertificate';
import { BackupSection } from './BackupSection';
import { HealthSection } from './HealthSection';
import { InterfacesSection } from './InterfacesSection';
import { ReportsSection } from './ReportsSection';
import { RestartStem } from './RestartStem';

export function DaemonSection(): ReactElement {
  const { t } = useTranslation('settings');
  const build = useBuildVersion();
  const { stats } = useAppContext();
  const facts = [
    { id: 'version', label: t('daemon.version'), value: build.version },
    { id: 'commit', label: t('daemon.commit'), value: build.commit },
    { id: 'build-time', label: t('daemon.buildTime'), value: build.buildTime },
    { id: 'uptime', label: t('daemon.uptime'), value: formatUptime(stats.uptime) },
  ];
  return (
    <>
      <Card title={t('daemon.title')} data-testid="settings-daemon">
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
          {facts.map((fact) => (
            <div key={fact.id} className="contents">
              <dt className="text-text-muted">{fact.label}</dt>
              <dd className="figure text-text-primary" data-testid={`daemon-${fact.id}`}>
                {fact.value}
              </dd>
            </div>
          ))}
        </dl>
        <RestartStem />
      </Card>
      <HealthSection />
      <InterfacesSection />
      <ReportsSection />
      <BackupSection />
      <Card title={t('trustCertificate.title')}>
        <TrustCertificate />
      </Card>
    </>
  );
}
