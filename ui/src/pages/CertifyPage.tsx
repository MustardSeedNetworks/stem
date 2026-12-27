import { useTranslation } from 'react-i18next';
import { ModuleGate } from '../components/ModuleGate';
import { PeerPairingCard } from '../components/PeerPairingCard';
import { RoleGuard } from '../components/RoleGuard';
import {
  PathCheckSection,
  RFC2889Section,
  RFC6349Section,
  TSNSection,
  TwoWaySection,
} from '../components/tests';
import { useAppContext } from '../contexts/AppContext';
import { needsPairing } from '../lib/pairing';

// Certify has one picker for each kind of test; Run starts what is ticked across
// all of them.
export function CertifyPage() {
  const { t } = useTranslation('pages');
  const {
    rfc2889Config,
    setRFC2889Config,
    pathCheckConfig,
    rfc6349Config,
    setRFC6349Config,
    twoWayConfig,
    setTwoWayConfig,
    setPathCheckConfig,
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
          <TwoWaySection
            selectedTests={selectedTests}
            onToggleTest={toggleTest}
            config={twoWayConfig}
            onConfigChange={setTwoWayConfig}
          />
          {needsPairing(selectedTests) ? <PeerPairingCard /> : null}
          <PathCheckSection
            selectedTests={selectedTests}
            onToggleTest={toggleTest}
            config={pathCheckConfig}
            onConfigChange={setPathCheckConfig}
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
