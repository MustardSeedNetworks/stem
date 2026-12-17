/**
 * @fileoverview HostStepCommand — one step only an administrator on the Stem
 *              host can take (reading the setup code or recovery token,
 *              creating the recovery trigger).
 * @description Shows why the step happens on the host, where to run it and the
 *              exact command, selectable and with a Copy button. The command
 *              and its shell come from the daemon (foundation securedir), never
 *              from the browser's platform: a Windows laptop administering a
 *              Linux host still needs a terminal there.
 */

import type { HostStep } from '@mustardseednetworks/auth-ui/hoststep';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';

interface HostStepCommandProps {
  step: HostStep;
  /** Why this step has to happen on the host, in the page's own words. */
  reason: string;
  testId: string;
}

export function HostStepCommand({ step, reason, testId }: HostStepCommandProps): ReactElement {
  const { t } = useTranslation('common');
  const [copied, setCopied] = useState(false);

  // Where the clipboard is missing or refuses, the command can still be
  // selected by hand.
  const copy = (): void => {
    navigator.clipboard?.writeText(step.command).then(
      () => setCopied(true),
      () => undefined,
    );
  };

  return (
    <div data-testid={testId} className="stack-sm">
      <p className="text-sm text-text-muted">{reason}</p>
      <p data-testid={`${testId}-shell`} className="text-xs text-text-muted">
        {step.shell === 'powershell-admin'
          ? t('hostStep.shell.powershellAdmin')
          : t('hostStep.shell.posix')}
      </p>
      <div className="flex min-w-0 items-center gap-compact rounded-xl border border-surface-border bg-surface-base pad-sm">
        <code
          data-testid={`${testId}-command`}
          className="code min-w-0 flex-1 select-all break-all"
        >
          {step.command}
        </code>
        <Button size="sm" variant="secondary" onClick={copy} data-testid={`${testId}-copy`}>
          {copied ? t('hostStep.copied') : t('hostStep.copy')}
        </Button>
      </div>
    </div>
  );
}
