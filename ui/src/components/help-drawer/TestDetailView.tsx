/**
 * TestDetailView
 *
 * Full documentation view for a single selected test: description, usage,
 * parameters, metrics, examples, tips and related tests. Extracted verbatim
 * from HelpDrawer. Section headings and other framing strings are localized;
 * the test content itself remains data-driven (English in the data file).
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { ChevronRight } from 'lucide-react';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { tests } from '../../data/help/tests';
import type { TestHelp } from '../../data/help/types';
import { CopyCommandButton } from './CopyCommandButton';

interface TestDetailViewProps {
  test: TestHelp;
  simpleMode: boolean;
  onBack: () => void;
  onCopy: (cmd: string) => void;
  copiedCommand: string | null;
  onSelectTest: (test: TestHelp) => void;
}

export function TestDetailView({
  test,
  simpleMode,
  onBack,
  onCopy,
  copiedCommand,
  onSelectTest,
}: TestDetailViewProps): ReactElement {
  const { t } = useTranslation('help');
  return (
    <div className="section-gap">
      {/* Back Button */}
      <Button
        variant="link"
        size="sm"
        onClick={onBack}
        data-testid="help-back-to-tests"
        icon={<ChevronRight className="w-4 h-4 rotate-180" />}
      >
        {t('detail.backToTests')}
      </Button>

      {/* Header */}
      <div>
        <h3 className="heading-3">{test.name}</h3>
        <p className="caption">{test.standard}</p>
      </div>

      {/* Description */}
      <div className="bg-surface-base rounded-lg pad">
        <h4 className="section-title mb-2">
          {simpleMode ? t('detail.descriptionSimple') : t('detail.descriptionTechnical')}
        </h4>
        <p className="body-small text-text-primary whitespace-pre-line">
          {simpleMode ? test.laymanDesc : test.techDesc}
        </p>
      </div>

      {/* When to Use */}
      <div className="bg-status-success/10 rounded-lg pad">
        <h4 className="section-title text-status-success mb-2">{t('detail.whenToUse')}</h4>
        <p className="body-small text-text-primary whitespace-pre-line">
          {t(`tests.${test.id}.whenToUse`)}
        </p>
      </div>

      {/* When NOT to Use */}
      {test.whenNotToUse ? (
        <div className="bg-status-warning/10 rounded-lg pad">
          <h4 className="section-title text-status-warning mb-2">{t('detail.whenNotToUse')}</h4>
          <p className="body-small text-text-primary whitespace-pre-line">{test.whenNotToUse}</p>
        </div>
      ) : null}

      {/* Parameters */}
      {test.parameters.length > 0 ? (
        <div>
          <h4 className="section-title mb-2">{t('detail.parameters')}</h4>
          <div className="stack-sm">
            {test.parameters.map((param) => (
              <div key={param.setting} className="bg-surface-base rounded-lg pad-sm">
                <div className="flex items-center gap-2">
                  <span className="body-small text-text-primary">{param.name}</span>
                  <code className="code bg-surface-raised px-1.5 py-0.5 rounded">
                    {param.setting}
                  </code>
                  {param.required ? (
                    <span className="caption text-status-warning">{t('detail.required')}</span>
                  ) : null}
                </div>
                <p className="caption mt-tight">
                  {t('detail.parameterMeta', { type: param.type, default: param.defaultValue })}
                </p>
                <p className="body-small text-text-secondary mt-tight">
                  {simpleMode ? param.laymanDesc : param.techDesc}
                </p>
              </div>
            ))}
          </div>
        </div>
      ) : null}

      {/* Metrics */}
      {test.metrics.length > 0 ? (
        <div>
          <h4 className="section-title mb-2">{t('detail.metrics')}</h4>
          <div className="stack-sm">
            {test.metrics.map((metric) => (
              <div key={metric.name} className="bg-surface-base rounded-lg pad-sm">
                <div className="flex items-center justify-between">
                  <span className="font-medium body-small">{metric.name}</span>
                  <span className="caption">{metric.unit}</span>
                </div>
                <p className="caption mt-tight text-status-success">
                  {t('detail.metricGood', { value: metric.goodRange })}
                </p>
                <p className="caption mt-0.5 text-status-warning">
                  {t('detail.metricBad', { value: metric.badMeaning })}
                </p>
              </div>
            ))}
          </div>
        </div>
      ) : null}

      {/* Examples */}
      {test.examples.length > 0 ? (
        <div>
          <h4 className="section-title mb-2">{t('detail.examples')}</h4>
          <div className="stack-sm">
            {test.examples.map((example) => (
              <div key={example.command} className="bg-surface-base rounded-lg pad-sm">
                <p className="caption mb-tight">{example.desc}</p>
                <div className="flex items-center justify-between bg-surface-raised pad-xs rounded">
                  <code className="caption font-mono text-brand-primary">$ {example.command}</code>
                  <CopyCommandButton
                    command={example.command}
                    copiedCommand={copiedCommand}
                    onCopy={onCopy}
                  />
                </div>
              </div>
            ))}
          </div>
        </div>
      ) : null}

      {/* Tips */}
      {test.tips.length > 0 ? (
        <div>
          <h4 className="section-title mb-2">{t('detail.tips')}</h4>
          <ul className="stack-xs">
            {test.tips.map((tip) => (
              <li key={tip} className="flex items-start gap-2 body-small text-text-secondary">
                <span className="text-brand-primary">-</span>
                {tip}
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      {/* See Also */}
      {test.seeAlso.length > 0 ? (
        <div className="pt-4 border-t border-surface-border">
          <h4 className="section-title mb-2">{t('detail.relatedTests')}</h4>
          <div className="flex flex-wrap items-center gap-2">
            {test.seeAlso.map((related: string) => {
              const relatedTest = tests[related];
              return !relatedTest ? (
                <a
                  key={related}
                  href={related}
                  target="_blank"
                  rel="noreferrer"
                  data-testid="help-standard-link"
                  className="caption underline text-brand-primary"
                >
                  {test.id === 'custom_stream'
                    ? t('detail.relatedMethodology')
                    : `${t('detail.standardReference')}: ${test.standard}`}
                </a>
              ) : (
                <Button
                  key={related}
                  variant="secondary"
                  size="xs"
                  onClick={() => onSelectTest(relatedTest)}
                >
                  {relatedTest.name}
                </Button>
              );
            })}
          </div>
        </div>
      ) : null}
    </div>
  );
}
