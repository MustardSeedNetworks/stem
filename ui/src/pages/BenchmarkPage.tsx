import { useTranslation } from 'react-i18next';
import { ModuleGate } from '../components/ModuleGate';
import { RoleGuard } from '../components/RoleGuard';
import { RFC2544Section } from '../components/tests';
import { useAppContext } from '../contexts/AppContext';

export function BenchmarkPage() {
  const { t } = useTranslation('pages');
  const { rfc2544Config, setRFC2544Config, selectedTests, toggleTest } = useAppContext();
  return (
    <RoleGuard requires="test_master" moduleName={t('benchmark.label')}>
      <ModuleGate path="/tests/benchmark">
        <RFC2544Section
          selectedTests={selectedTests}
          onToggleTest={toggleTest}
          config={rfc2544Config}
          onConfigChange={setRFC2544Config}
        />
      </ModuleGate>
    </RoleGuard>
  );
}
