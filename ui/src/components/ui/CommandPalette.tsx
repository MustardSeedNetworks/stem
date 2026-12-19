/**
 * stem's command palette: the shared cmdk palette (ui-shared CommandPalette)
 * with stem's router, labels and logger. App owns Cmd+K / Ctrl+K, because it
 * opens a palette that is not mounted until first use, so the palette's own
 * binding is off.
 */
import {
  CommandPalette as SharedCommandPalette,
  type CommandPaletteProps as SharedCommandPaletteProps,
} from '@mustardseednetworks/ui-shared/CommandPalette';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { logError } from '../../utils/logger';

export type CommandPaletteProps = Omit<
  SharedCommandPaletteProps,
  'labels' | 'navigate' | 'onNavigateError' | 'bindShortcut'
>;

export function CommandPalette(props: CommandPaletteProps): ReactElement {
  const { t } = useTranslation('common');
  const navigate = useNavigate();
  return (
    <SharedCommandPalette
      {...props}
      bindShortcut={false}
      navigate={navigate}
      onNavigateError={(error, path) =>
        logError(error, {
          component: 'CommandPalette',
          action: 'navigate',
          additionalData: { path },
        })
      }
      labels={{
        dialog: t('commandPalette.label'),
        close: t('accessibility.closeCommandPalette'),
        placeholder: t('prompts.commandSearch'),
        escape: t('commandPalette.escape'),
        empty: t('labels.noResults'),
        actions: t('commandPalette.actions'),
        openSettings: t('accessibility.openSettings'),
        openHelp: t('accessibility.openHelp'),
        switchToLight: t('accessibility.switchToLightMode'),
        switchToDark: t('accessibility.switchToDarkMode'),
      }}
    />
  );
}
