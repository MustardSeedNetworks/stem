import { useTranslation } from 'react-i18next';
import { ModuleGate } from '../components/ModuleGate';
import { RoleGuard } from '../components/RoleGuard';
import { ProbeSection } from '../components/tests';
import { useAppContext } from '../contexts/AppContext';

export function MeasurePage() {
  const { t } = useTranslation('pages');
  const { probeConfig, setProbeConfig, selectedTests, toggleTest } = useAppContext();
  return (
    <RoleGuard requires="test_master" moduleName={t('measure.label')}>
      <ModuleGate path="/tests/measure">
        <ProbeSection
          selectedTests={selectedTests}
          onToggleTest={toggleTest}
          config={probeConfig}
          onConfigChange={setProbeConfig}
        />
      </ModuleGate>
    </RoleGuard>
  );
}
