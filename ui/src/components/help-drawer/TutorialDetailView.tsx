/**
 * TutorialDetailView
 *
 * Step-by-step walkthrough for a single selected tutorial. Extracted verbatim
 * from HelpDrawer. The back button and the "Expected"/"Tip" labels are
 * localized; tutorial step content remains data-driven.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { ChevronRight } from 'lucide-react';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import type { Tutorial, TutorialStep } from '../../data/help/types';
import { CopyCommandButton } from './CopyCommandButton';

interface TutorialDetailViewProps {
  tutorial: Tutorial;
  onBack: () => void;
  onCopy: (cmd: string) => void;
  copiedCommand: string | null;
}

export function TutorialDetailView({
  tutorial,
  onBack,
  onCopy,
  copiedCommand,
}: TutorialDetailViewProps): ReactElement {
  const { t } = useTranslation('help');
  return (
    <div className="section-gap">
      {/* Back Button */}
      <Button
        variant="link"
        size="sm"
        onClick={onBack}
        icon={<ChevronRight className="w-4 h-4 rotate-180" />}
      >
        {t('tutorials.backToTutorials')}
      </Button>

      {/* Header */}
      <div>
        <h3 className="heading-3">{tutorial.title}</h3>
        <div className="flex items-center gap-2 mt-tight">
          <span className="caption">{tutorial.duration}</span>
          <span className="caption px-1.5 py-0.5 bg-surface-base rounded">{tutorial.level}</span>
        </div>
        <p className="body-small text-text-secondary mt-inline">{tutorial.description}</p>
      </div>

      {/* Steps */}
      <div className="stack-lg">
        {tutorial.steps.map((step: TutorialStep, stepIndex: number) => (
          <div key={step.title} className="bg-surface-base rounded-lg pad">
            <div className="flex items-center gap-2 mb-2">
              <span className="w-6 h-6 text-xs font-medium rounded-full bg-brand-primary text-on-brand flex items-center justify-center">
                {stepIndex + 1}
              </span>
              <h4 className="font-medium body-small text-text-primary">{step.title}</h4>
            </div>
            <p className="body-small text-text-secondary whitespace-pre-line mb-heading">
              {step.content}
            </p>
            {step.command ? (
              <div className="flex items-center justify-between bg-surface-raised pad-xs mb-2 rounded">
                <code className="caption font-mono text-brand-primary">$ {step.command}</code>
                <CopyCommandButton
                  command={step.command}
                  copiedCommand={copiedCommand}
                  onCopy={onCopy}
                />
              </div>
            ) : null}
            {step.expected ? (
              <div className="caption bg-surface-raised pad-xs rounded">
                {t('tutorials.expected', { value: step.expected })}
              </div>
            ) : null}
            {step.tip ? (
              <div className="mt-inline caption pad-xs bg-status-info/10 text-status-info-strong rounded">
                {t('tutorials.tip', { value: step.tip })}
              </div>
            ) : null}
          </div>
        ))}
      </div>
    </div>
  );
}
