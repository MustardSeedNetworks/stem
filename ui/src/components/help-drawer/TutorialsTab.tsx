/**
 * TutorialsTab
 *
 * Search-filterable list of tutorial summaries. Extracted verbatim from
 * HelpDrawer. The framing intro string is localized; tutorial titles,
 * durations, levels and descriptions remain data-driven.
 */

import { Card } from '@mustardseednetworks/ui-shared/Card';
import { ChevronRight } from 'lucide-react';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { tutorials } from '../../data/help/tutorials';
import type { Tutorial } from '../../data/help/types';

interface TutorialsTabProps {
  searchQuery: string;
  onSelectTutorial: (tutorial: Tutorial) => void;
}

export function TutorialsTab({ searchQuery, onSelectTutorial }: TutorialsTabProps): ReactElement {
  const { t } = useTranslation('help');
  const tutorialList: Tutorial[] = Object.values(tutorials);
  const filtered = searchQuery
    ? tutorialList.filter(
        (tutorial: Tutorial) =>
          tutorial.title.toLowerCase().includes(searchQuery.toLowerCase()) ||
          tutorial.description.toLowerCase().includes(searchQuery.toLowerCase()),
      )
    : tutorialList;

  return (
    <div className="section-gap">
      <p className="body-small text-text-muted">{t('tutorials.intro')}</p>
      {/* The whole card is the target, so it is as tall as its text. */}
      <div className="stack-sm" data-control-scale-exempt="">
        {filtered.map((tutorial: Tutorial) => (
          <Card
            key={tutorial.id}
            title={tutorial.title}
            subtitle={`${tutorial.duration} · ${tutorial.level}`}
            headingLevel={3}
            onClick={(): void => onSelectTutorial(tutorial)}
            headerAction={<ChevronRight className="h-4 w-4 text-text-muted" aria-hidden="true" />}
          >
            <p className="caption text-text-secondary">{tutorial.description}</p>
          </Card>
        ))}
      </div>
    </div>
  );
}
