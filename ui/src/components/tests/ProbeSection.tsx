/**
 * ProbeSection Component
 *
 * Round-trip delay and loss with a light stream of UDP frames.
 */

import { Card } from '@mustardseednetworks/ui-shared/Card';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { type ProbeConfig, ProbeConfigForm } from '../ProbeConfigForm';
import { TestCheckbox } from './TestCheckbox';
import type { TestDefinition, TestSectionProps } from './types';

interface ProbeSectionProps extends TestSectionProps {
  config: ProbeConfig;
  onConfigChange: (config: ProbeConfig) => void;
}

/** Test ID to translation key mapping - keys match backend test identifiers */
const testKeyMap: Map<string, string> = new Map([['udp_probe', 'probe']]);

const testIds: string[] = [...testKeyMap.keys()];

export function ProbeSection({
  selectedTests,
  onToggleTest,
  config,
  onConfigChange,
}: ProbeSectionProps): React.JSX.Element {
  const { t } = useTranslation('settings');

  const tests: TestDefinition[] = useMemo(
    () =>
      testIds.map((id) => {
        const key = testKeyMap.get(id);
        return {
          id,
          name: t(`tests.probe.${key}.name` as never),
          desc: t(`tests.probe.${key}.desc` as never),
          tooltip: t(`tests.probe.${key}.tooltip` as never),
        };
      }),
    [t],
  );

  const selectedCount = useMemo(
    () => selectedTests.filter((test) => test === 'udp_probe').length,
    [selectedTests],
  );

  const hasSelectedTests = selectedCount > 0;

  return (
    <Card
      title={t('tests.probe.title')}
      headerAction={<span className="figure text-sm text-text-muted">{selectedCount}/1</span>}
      data-testid="test-picker-probe"
    >
      <div className="stack-lg">
        {/* Test Selection */}
        <div className="stack-sm">
          {tests.map((test) => (
            <TestCheckbox
              key={test.id}
              test={test}
              checked={selectedTests.includes(test.id)}
              onChange={(): void => onToggleTest(test.id)}
            />
          ))}
        </div>

        {/* Configuration Form */}
        {hasSelectedTests && (
          <div className="border-t border-surface-border pt-4">
            <ProbeConfigForm
              config={config}
              setConfig={onConfigChange}
              selectedTests={selectedTests}
            />
          </div>
        )}
      </div>
    </Card>
  );
}

export default ProbeSection;
