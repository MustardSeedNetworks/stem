import { useTranslation } from 'react-i18next';
import { ModuleGate } from '../components/ModuleGate';
import { RoleGuard } from '../components/RoleGuard';
import { MEFSection, Y1564Section } from '../components/tests';
import { useAppContext } from '../contexts/AppContext';

// MEF runs on the Y.1564 service parameters, so its picker sits under the
// Y.1564 form rather than carrying a form of its own.
export function ServiceTestPage() {
  const { t } = useTranslation('pages');
  const { y1564Config, setY1564Config, selectedTests, toggleTest } = useAppContext();
  return (
    <RoleGuard requires="test_master" moduleName={t('serviceTest.label')}>
      <ModuleGate path="/tests/servicetest">
        <div className="stack-lg">
          <Y1564Section
            selectedTests={selectedTests}
            onToggleTest={toggleTest}
            config={y1564Config}
            onConfigChange={setY1564Config}
          />
          <MEFSection selectedTests={selectedTests} onToggleTest={toggleTest} />
        </div>
      </ModuleGate>
    </RoleGuard>
  );
}
