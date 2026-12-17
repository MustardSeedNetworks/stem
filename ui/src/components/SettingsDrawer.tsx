/**
 * SettingsDrawer Component
 *
 * Configuration panel for Stem: the shared RightDrawer with SettingsTabs.
 *
 * The drawer holds app-wide concerns, one tab each, in the fleet order:
 *   - General: theme and language
 *   - License & updates: license management and automatic updates (ADR-0012)
 *   - Account: two-factor authentication and passkeys
 *   - Daemon: the build the daemon runs and its uptime
 *
 * Tests are configured and run on their own module pages, not here. Role
 * selection lives in the rail footer's product slot.
 */

import { RightDrawer } from '@mustardseednetworks/ui-shared/RightDrawer';
import { SettingsTabs } from '@mustardseednetworks/ui-shared/SettingsTabs';
import { Cog, KeyRound, Server, ShieldCheck } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AccountSection } from './account/AccountSection';
import { LicenseSection } from './LicenseSection';
import { AppearanceSection, DaemonSection, LanguageSection, UpdateSection } from './settings';

interface SettingsDrawerProps {
  isOpen: boolean;
  onClose: () => void;
}

type TabId = 'general' | 'license' | 'account' | 'daemon';

export function SettingsDrawer({ isOpen, onClose }: SettingsDrawerProps): React.ReactElement {
  const { t } = useTranslation(['common', 'settings']);
  const [tab, setTab] = useState<TabId>('general');

  const tabs = [
    { id: 'general', label: t('settings:tabs.general'), icon: <Cog className="h-4 w-4" /> },
    { id: 'license', label: t('settings:tabs.license'), icon: <KeyRound className="h-4 w-4" /> },
    {
      id: 'account',
      label: t('settings:tabs.account'),
      icon: <ShieldCheck className="h-4 w-4" />,
    },
    { id: 'daemon', label: t('settings:tabs.daemon'), icon: <Server className="h-4 w-4" /> },
  ];

  return (
    <RightDrawer
      open={isOpen}
      onClose={onClose}
      title={t('settings:title')}
      closeLabel={t('accessibility.closeSettings')}
      data-testid="settings-drawer"
    >
      <SettingsTabs
        tabs={tabs}
        value={tab}
        onChange={(id): void => setTab(id as TabId)}
        label={t('settings:tabs.label')}
      >
        <div className="stack-lg">
          {tab === 'general' ? (
            <>
              <AppearanceSection />
              <LanguageSection />
            </>
          ) : null}

          {tab === 'license' ? (
            <>
              <LicenseSection />
              <UpdateSection />
            </>
          ) : null}

          {tab === 'account' ? <AccountSection /> : null}

          {tab === 'daemon' ? <DaemonSection /> : null}
        </div>
      </SettingsTabs>
    </RightDrawer>
  );
}

export default SettingsDrawer;
