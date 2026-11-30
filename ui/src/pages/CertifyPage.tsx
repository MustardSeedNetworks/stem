import { useTranslation } from 'react-i18next';
import { ModuleGate } from '../components/ModuleGate';
import { RoleGuard } from '../components/RoleGuard';
import { RFC2889Section, RFC6349Section, TSNSection } from '../components/tests';
import { useAppContext } from '../contexts/AppContext';

// Certify covers three standards, one picker each; Run starts what is ticked
// across all three.
export function CertifyPage() {
  const { t } = useTranslation('pages');
  const {
    rfc2889Config,
    setRFC2889Config,
    rfc6349Config,
    setRFC6349Config,
    tsnConfig,
    setTSNConfig,
    selectedTests,
    toggleTest,
  } = useAppContext();

  return (
    <RoleGuard requires="test_master" moduleName={t('certify.label')}>
      <ModuleGate path="/tests/certify">
        <div className="stack-lg">
          <RFC2889Section
            selectedTests={selectedTests}
            onToggleTest={toggleTest}
            config={rfc2889Config}
            onConfigChange={setRFC2889Config}
          />
          <RFC6349Section
            selectedTests={selectedTests}
            onToggleTest={toggleTest}
            config={rfc6349Config}
            onConfigChange={setRFC6349Config}
          />
          <TSNSection
            selectedTests={selectedTests}
            onToggleTest={toggleTest}
            config={tsnConfig}
            onConfigChange={setTSNConfig}
          />
        </div>
      </ModuleGate>
    </RoleGuard>
  );
}
