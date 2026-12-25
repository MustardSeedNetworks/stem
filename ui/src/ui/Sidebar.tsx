/**
 * The shell's layout: the shared rail, or the phone menu below `lg`, beside
 * the page. What they look like and do lives in ui-shared (`AppRail`,
 * `MobileNav`), the same in every product; Stem passes its pages, its mark and
 * its texts.
 */

import type {
  AppNavGroup,
  AppNavLinkProps,
  AppNavProps,
} from '@mustardseednetworks/ui-shared/AppNav';
import { AppRail } from '@mustardseednetworks/ui-shared/AppRail';
import { SIBLINGS_PATH } from '@mustardseednetworks/ui-shared/AppSwitcher';
import { MobileNav } from '@mustardseednetworks/ui-shared/MobileNav';
import type { RailStatus } from '@mustardseednetworks/ui-shared/RailFooter';
import type { RailProductSlotProps } from '@mustardseednetworks/ui-shared/RailProductSlot';
import { SkipLink } from '@mustardseednetworks/ui-shared/SkipLink';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation } from 'react-router';
import msnLogo from '../assets/msn-logo.svg';
import { authFetch } from '../stores/auth-store';
import { safeStorage } from '../utils/storage';
import { ProductMark } from './ProductMark';

interface SidebarLayoutProps {
  groups: readonly AppNavGroup[];
  version?: string;
  children: ReactNode;
  status?: RailStatus;
  /** The one product control in the footer: stem's Reflector / Test Master switch. */
  productSlot?: RailProductSlotProps;
  onToggleTheme: () => void;
  isDark: boolean;
  /** Without it there is no sign-out button. */
  onLogout?: () => void;
  onOpenHelp: () => void;
  onOpenSettings: () => void;
}

// Module-level so the switcher's effect keeps one identity across renders.
async function loadSiblings(): Promise<unknown> {
  const response = await authFetch(SIBLINGS_PATH);
  return response.json();
}

const renderNavLink = ({ href, ...props }: AppNavLinkProps) => <Link to={href} {...props} />;

export function SidebarLayout({
  groups,
  version,
  children,
  status,
  productSlot,
  onOpenHelp,
  onOpenSettings,
  onToggleTheme,
  isDark,
  onLogout,
}: SidebarLayoutProps) {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const nav: AppNavProps = {
    groups,
    currentPath: pathname,
    renderLink: renderNavLink,
    brand: { mark: <ProductMark />, name: t('app.title') },
    footer: {
      ...(status ? { status } : {}),
      ...(productSlot ? { productSlot } : {}),
      apps: { label: t('labels.apps'), load: loadSiblings },
      help: { label: t('labels.help'), onClick: onOpenHelp },
      settings: { label: t('labels.settings'), onClick: onOpenSettings },
      theme: {
        label: isDark ? t('accessibility.switchToLightMode') : t('accessibility.switchToDarkMode'),
        onClick: onToggleTheme,
        isDark,
      },
      ...(onLogout ? { signOut: { label: t('buttons.logout'), onClick: onLogout } } : {}),
      ...(version ? { version: { value: version, label: t('labels.version') } } : {}),
      mark: { src: msnLogo, name: t('app.company') },
    },
    labels: {
      navigation: t('accessibility.navigationRail'),
      menu: t('accessibility.navigationMenu'),
      openMenu: t('accessibility.openMenu'),
      closeMenu: t('accessibility.closeMenu'),
      collapse: t('accessibility.collapseSidebar'),
      expand: t('accessibility.expandSidebar'),
    },
  };

  return (
    <div className="min-h-screen text-text-primary bg-gradient-to-br from-surface-base via-surface-raised to-surface-deep lg:flex">
      <SkipLink label={t('accessibility.skipToContent')} />
      <MobileNav {...nav} />
      <AppRail {...nav} storage={safeStorage} />
      <main
        id="main-content"
        tabIndex={-1}
        data-testid="page-content"
        className="min-w-0 flex-1 focus:outline-none"
      >
        <div className="pad">{children}</div>
      </main>
    </div>
  );
}
