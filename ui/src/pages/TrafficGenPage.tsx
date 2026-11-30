import { useTranslation } from 'react-i18next';
import { ModuleGate } from '../components/ModuleGate';
import { RoleGuard } from '../components/RoleGuard';
import { TrafficGenSection } from '../components/tests';
import { useAppContext } from '../contexts/AppContext';

export function TrafficGenPage() {
  const { t } = useTranslation('pages');
  const { trafficGenConfig, setTrafficGenConfig, selectedTests, toggleTest } = useAppContext();
  return (
    <RoleGuard requires="test_master" moduleName={t('trafficGen.label')}>
      <ModuleGate path="/tests/trafficgen">
        <TrafficGenSection
          selectedTests={selectedTests}
          onToggleTest={toggleTest}
          config={trafficGenConfig}
          onConfigChange={setTrafficGenConfig}
        />
      </ModuleGate>
    </RoleGuard>
  );
}
