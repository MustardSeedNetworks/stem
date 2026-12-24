/**
 * TestCard
 *
 * Compact, clickable summary row for a single test. Rendered in the Tests
 * tab list and category groups. Extracted verbatim from HelpDrawer.
 */

import { Card } from '@mustardseednetworks/ui-shared/Card';
import { ChevronRight } from 'lucide-react';
import type { ReactElement } from 'react';
import type { TestHelp } from '../../data/help/types';

interface TestCardProps {
  test: TestHelp;
  simpleMode: boolean;
  onClick: () => void;
}

export function TestCard({ test, simpleMode, onClick }: TestCardProps): ReactElement {
  return (
    // The whole card is the target, so it is as tall as its text.
    <div data-control-scale-exempt="">
      <Card
        title={test.name}
        subtitle={test.standard}
        headingLevel={3}
        padding="sm"
        onClick={onClick}
        headerAction={<ChevronRight className="h-4 w-4 text-text-muted" aria-hidden="true" />}
      >
        <p className="caption text-text-secondary line-clamp-2">
          {simpleMode ? test.laymanDesc.split('\n')[0] : test.summary}
        </p>
      </Card>
    </div>
  );
}
