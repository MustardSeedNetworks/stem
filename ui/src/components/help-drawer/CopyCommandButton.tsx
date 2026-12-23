/** The Copy button beside an example or tutorial command. */
import { CopyButton } from '@mustardseednetworks/ui-shared/CopyButton';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';

export function CopyCommandButton({ command }: { command: string }): ReactElement {
  const { t } = useTranslation('help');
  return (
    <CopyButton
      text={command}
      size="xs"
      className="shrink-0"
      labels={{
        copy: t('detail.copyCommand'),
        copied: t('detail.copied'),
        failed: t('detail.copyFailed'),
      }}
    />
  );
}
