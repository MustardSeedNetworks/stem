/**
 * Y1564Section Component
 *
 * ITU-T Y.1564 / EtherSAM service activation testing.
 * Includes: Configuration Test, Performance Test, Full Test.
 */

import { Card } from '@mustardseednetworks/ui-shared/Card';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { hasGroupTests } from '../../lib/testGroups';
import { type Y1564Config, Y1564ConfigForm } from '../Y1564ConfigForm';
import { TestCheckbox } from './TestCheckbox';
import type { TestDefinition, TestSectionProps } from './types';

interface Y1564SectionProps extends TestSectionProps {
  config: Y1564Config;
  onConfigChange: (config: Y1564Config) => void;
}

/** Test ID to translation key mapping - keys match backend test identifiers */
const testKeyMap: Map<string, string> = new Map([
  ['y1564_config', 'config'],
  ['y1564_perf', 'performance'],
  ['y1564', 'full'],
]);

const testIds: string[] = [...testKeyMap.keys()];

export function Y1564Section({
  selectedTests,
  onToggleTest,
  config,
  onConfigChange,
}: Y1564SectionProps): React.JSX.Element {
  const { t } = useTranslation('settings');

  const tests: TestDefinition[] = useMemo(
    () =>
      testIds.map((id) => {
        const key = testKeyMap.get(id);
        return {
          id,
          name: t(`tests.y1564.${key}.name` as never),
          desc: t(`tests.y1564.${key}.desc` as never),
          tooltip: t(`tests.y1564.${key}.tooltip` as never),
        };
      }),
    [t],
  );

  const selectedCount = useMemo(
    () => selectedTests.filter((test) => test.startsWith('y1564')).length,
    [selectedTests],
  );

  return (
    <Card
      title={t('tests.y1564.title')}
      headerAction={<span className="figure text-sm text-text-muted">{selectedCount}/3</span>}
      data-testid="test-picker-y1564"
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

        {/* The MEF tests run with these settings too. */}
        {hasGroupTests('y1564', selectedTests) && (
          <div className="border-t border-surface-border pt-4">
            <Y1564ConfigForm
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

export default Y1564Section;
