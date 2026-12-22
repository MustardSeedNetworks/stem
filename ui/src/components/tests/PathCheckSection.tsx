/**
 * PathCheckSection Component
 *
 * Path checks with UDP frames the size of a TCP segment.
 */

import { Card } from '@mustardseednetworks/ui-shared/Card';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { type PathCheckConfig, PathCheckConfigForm } from '../PathCheckConfigForm';
import { TestCheckbox } from './TestCheckbox';
import type { TestDefinition, TestSectionProps } from './types';

interface PathCheckSectionProps extends TestSectionProps {
  config: PathCheckConfig;
  onConfigChange: (config: PathCheckConfig) => void;
}

/** Test ID to translation key mapping - keys match backend test identifiers */
const testKeyMap: Map<string, string> = new Map([
  ['pathcheck_throughput', 'throughput'],
  ['pathcheck_rtt', 'rtt'],
]);

const testIds: string[] = [...testKeyMap.keys()];

export function PathCheckSection({
  selectedTests,
  onToggleTest,
  config,
  onConfigChange,
}: PathCheckSectionProps): React.JSX.Element {
  const { t } = useTranslation('settings');

  const tests: TestDefinition[] = useMemo(
    () =>
      testIds.map((id) => {
        const key = testKeyMap.get(id);
        return {
          id,
          name: t(`tests.pathCheck.${key}.name` as never),
          desc: t(`tests.pathCheck.${key}.desc` as never),
          tooltip: t(`tests.pathCheck.${key}.tooltip` as never),
        };
      }),
    [t],
  );

  const selectedCount = useMemo(
    () => selectedTests.filter((test) => test.startsWith('pathcheck_')).length,
    [selectedTests],
  );

  const hasSelectedTests = selectedCount > 0;

  return (
    <Card
      title={t('tests.pathCheck.title')}
      headerAction={<span className="figure text-sm text-text-muted">{selectedCount}/2</span>}
      data-testid="test-picker-pathCheck"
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
            <PathCheckConfigForm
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

export default PathCheckSection;
