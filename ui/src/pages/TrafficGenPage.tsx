import { ModuleGate } from '../components/ModuleGate';
import { RoleGuard } from '../components/RoleGuard';
import { TrafficGenSection } from '../components/tests';
import { useAppContext } from '../contexts/AppContext';

export function TrafficGenPage() {
  const { trafficGenConfig, setTrafficGenConfig, selectedTests, toggleTest } = useAppContext();
  return (
    <RoleGuard requires="test_master" moduleName="TrafficGen">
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
