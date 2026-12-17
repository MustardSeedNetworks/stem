/**
 * TestCheckbox Component
 *
 * Reusable checkbox for test selection, with the test's help beside it.
 * Used by every standard's picker on the module pages.
 */

import { Checkbox } from '@mustardseednetworks/ui-shared/Checkbox';
import { HelpIcon } from '@mustardseednetworks/ui-shared/HelpIcon';
import { useTranslation } from 'react-i18next';
import type { TestDefinition } from './types';

interface TestCheckboxProps {
  test: TestDefinition;
  checked: boolean;
  onChange: () => void;
}

export function TestCheckbox({ test, checked, onChange }: TestCheckboxProps): React.JSX.Element {
  const { t } = useTranslation('common');
  return (
    <div className="flex items-start gap-1 rounded-lg p-2 hover:bg-surface-hover">
      <Checkbox
        className="min-w-0 flex-1"
        data-testid={`test-checkbox-${test.id}`}
        checked={checked}
        onChange={onChange}
        label={test.name}
        description={test.desc}
      />
      <HelpIcon
        data-testid="help-icon"
        label={t('help.label', { topic: test.name })}
        text={test.tooltip}
      />
    </div>
  );
}

export default TestCheckbox;
