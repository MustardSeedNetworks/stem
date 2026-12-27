/**
 * TwoWaySection Component
 *
 * Both directions at once, each at its own rate, against a paired reflector.
 */

import { Card } from '@mustardseednetworks/ui-shared/Card';
import { useTranslation } from 'react-i18next';
import { type TwoWayConfig, TwoWayConfigForm } from '../TwoWayConfigForm';
import { TestCheckbox } from './TestCheckbox';
import type { TestSectionProps } from './types';

interface TwoWaySectionProps extends TestSectionProps {
  config: TwoWayConfig;
  onConfigChange: (config: TwoWayConfig) => void;
}

const ID = 'two_way_throughput';

export function TwoWaySection({
  selectedTests,
  onToggleTest,
  config,
  onConfigChange,
}: TwoWaySectionProps): React.JSX.Element {
  const { t } = useTranslation('settings');
  const selected = selectedTests.includes(ID);
  return (
    <Card
      title={t('tests.twoWay.title')}
      headerAction={
        <span className="figure text-sm text-text-muted">{`${selected ? 1 : 0}/1`}</span>
      }
      data-testid="test-picker-two-way"
    >
      <div className="stack-lg">
        <TestCheckbox
          test={{
            id: ID,
            name: t('tests.twoWay.throughput.name'),
            desc: t('tests.twoWay.throughput.desc'),
            tooltip: t('tests.twoWay.throughput.tooltip'),
          }}
          checked={selected}
          onChange={(): void => onToggleTest(ID)}
        />
        {selected ? (
          <div className="border-t border-surface-border pt-4">
            <TwoWayConfigForm
              config={config}
              setConfig={onConfigChange}
              selectedTests={selectedTests}
            />
          </div>
        ) : null}
      </div>
    </Card>
  );
}
