import { useTranslation } from 'react-i18next';
import { ModuleGate } from '../components/ModuleGate';
import { RoleGuard } from '../components/RoleGuard';
import { Y1731Section } from '../components/tests';
import { useAppContext } from '../contexts/AppContext';

export function MeasurePage() {
  const { t } = useTranslation('pages');
  const { y1731Config, setY1731Config, selectedTests, toggleTest } = useAppContext();
  return (
    <RoleGuard requires="test_master" moduleName={t('measure.label')}>
      <ModuleGate path="/tests/measure">
        <Y1731Section
          selectedTests={selectedTests}
          onToggleTest={toggleTest}
          config={y1731Config}
          onConfigChange={setY1731Config}
        />
      </ModuleGate>
    </RoleGuard>
  );
}
