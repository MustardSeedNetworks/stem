/**
 * SettingsDrawer Component
 *
 * Configuration panel for Stem: the shared RightDrawer with SettingsTabs.
 *
 * The drawer holds app-global concerns, one tab each:
 *   - General: theme, language, automatic updates (ADR-0012)
 *   - License: license management
 *
 * Tests are configured and run on their own module pages, not here. Role
 * selection lives in the header RoleChip, interface selection in the
 * HeaderInterfaceSelector.
 */

import { Cog, KeyRound } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { RightDrawer } from '../shared/RightDrawer';
import { SettingsTabs } from '../shared/SettingsTabs';
import { LicenseSection } from './LicenseSection';
import { AppearanceSection, LanguageSection, UpdateSection } from './settings';

interface SettingsDrawerProps {
  isOpen: boolean;
  onClose: () => void;
}

type TabId = 'general' | 'license';

export function SettingsDrawer({ isOpen, onClose }: SettingsDrawerProps): React.ReactElement {
  const { t } = useTranslation(['common', 'settings']);
  const [tab, setTab] = useState<TabId>('general');

  const tabs = [
    { id: 'general', label: t('settings:tabs.general'), icon: <Cog className="h-4 w-4" /> },
    { id: 'license', label: t('settings:tabs.license'), icon: <KeyRound className="h-4 w-4" /> },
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
              <UpdateSection />
            </>
          ) : null}

          {tab === 'license' ? <LicenseSection /> : null}
        </div>
      </SettingsTabs>
    </RightDrawer>
  );
}

export default SettingsDrawer;
