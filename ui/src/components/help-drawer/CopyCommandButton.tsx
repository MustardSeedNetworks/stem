/**
 * CopyCommandButton
 *
 * Copy-to-clipboard control rendered beside example/tutorial commands.
 * Markup extracted verbatim from the inline copy buttons in HelpDrawer so
 * the detail views can share a single implementation. Chrome strings
 * (tooltip + aria-label) are localized.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Tooltip } from '@mustardseednetworks/ui-shared/Tooltip';
import { Check, Copy } from 'lucide-react';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';

interface CopyCommandButtonProps {
  command: string;
  copiedCommand: string | null;
  onCopy: (cmd: string) => void;
}

export function CopyCommandButton({
  command,
  copiedCommand,
  onCopy,
}: CopyCommandButtonProps): ReactElement {
  const { t } = useTranslation('help');
  return (
    <Tooltip text={t('detail.copyCommand')}>
      <Button
        variant="ghost"
        size="xs"
        iconOnly
        onClick={(): void => onCopy(command)}
        aria-label={t('detail.copyCommandAria')}
        icon={
          copiedCommand === command ? (
            <Check className="h-3 w-3 text-status-success" />
          ) : (
            <Copy className="h-3 w-3 text-text-muted" />
          )
        }
      />
    </Tooltip>
  );
}
