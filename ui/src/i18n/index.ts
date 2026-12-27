/**
 * i18n Configuration
 *
 * Configures react-i18next for internationalization.
 * Translations are loaded from the shared locales directory (internal/i18n/locales).
 *
 * Supported languages:
 * - English (en) - default
 * - Spanish (es)
 *
 * Usage in components:
 * ```tsx
 * import { useTranslation } from 'react-i18next';
 *
 * function MyComponent() {
 *   const { t } = useTranslation('common');
 *   return <Button>{t('buttons.start')}</Button>;
 * }
 * ```
 */

// Import English translations
import enCli from '@locales/en/cli.json';
import enCommon from '@locales/en/common.json';
import enErrors from '@locales/en/errors.json';
import enFailures from '@locales/en/failures.json';
import enHelp from '@locales/en/help.json';
import enPages from '@locales/en/pages.json';
import enParams from '@locales/en/params.json';
import enReasons from '@locales/en/reasons.json';
import enRecovery from '@locales/en/recovery.json';
import enRefusals from '@locales/en/refusals.json';
import enSecurity from '@locales/en/security.json';
import enSettings from '@locales/en/settings.json';
import enSetup from '@locales/en/setup.json';
// Import Spanish translations
import esCli from '@locales/es/cli.json';
import esCommon from '@locales/es/common.json';
import esErrors from '@locales/es/errors.json';
import esFailures from '@locales/es/failures.json';
import esHelp from '@locales/es/help.json';
import esPages from '@locales/es/pages.json';
import esParams from '@locales/es/params.json';
import esReasons from '@locales/es/reasons.json';
import esRecovery from '@locales/es/recovery.json';
import esRefusals from '@locales/es/refusals.json';
import esSecurity from '@locales/es/security.json';
import esSettings from '@locales/es/settings.json';
import esSetup from '@locales/es/setup.json';
import i18n, { type Resource } from 'i18next';
import LanguageDetector from 'i18next-browser-languagedetector';
import { initReactI18next } from 'react-i18next';
import { logError } from '../utils/logger';

/**
 * Available languages configuration.
 */
export const languages = [
  { code: 'en', label: 'English', nativeLabel: 'English' },
  { code: 'es', label: 'Spanish', nativeLabel: 'Español' },
] as const;

export type LanguageCode = (typeof languages)[number]['code'];

/**
 * Translation namespaces.
 */
export const namespaces = [
  'common',
  'errors',
  'failures',
  'reasons',
  'refusals',
  'recovery',
  'security',
  'settings',
  'setup',
  'cli',
  'params',
  'help',
  'pages',
] as const;

export type Namespace = (typeof namespaces)[number];

/**
 * Default namespace used when none is specified.
 */
export const defaultNs: Namespace = 'common';

/**
 * Resources organized by language and namespace.
 */
const resources: Resource = {
  en: {
    common: enCommon,
    errors: enErrors,
    failures: enFailures,
    reasons: enReasons,
    refusals: enRefusals,
    recovery: enRecovery,
    security: enSecurity,
    settings: enSettings,
    setup: enSetup,
    cli: enCli,
    params: enParams,
    help: enHelp,
    pages: enPages,
  },
  es: {
    common: esCommon,
    errors: esErrors,
    failures: esFailures,
    reasons: esReasons,
    refusals: esRefusals,
    recovery: esRecovery,
    security: esSecurity,
    settings: esSettings,
    setup: esSetup,
    cli: esCli,
    params: esParams,
    help: esHelp,
    pages: esPages,
  },
};

i18n
  .use(LanguageDetector)
  .use(initReactI18next)
  .init({
    resources,
    fallbackLng: 'en',
    supportedLngs: ['en', 'es'],
    defaultNS: defaultNs,
    ns: namespaces,

    // Detection options
    detection: {
      // Order of language detection
      order: ['localStorage', 'navigator', 'htmlTag'],
      // Cache user language preference
      caches: ['localStorage'],
      // localStorage key
      lookupLocalStorage: 'stem-language',
    },

    interpolation: {
      // React already escapes values
      escapeValue: false,
    },

    // Test output is a gate: verbose library diagnostics would hide React warnings.
    debug: import.meta.env.DEV && import.meta.env.MODE !== 'test',
  })
  .catch((error: unknown) => {
    // Not recoverable: the app falls back to the keys' English strings.
    logError(error, { component: 'i18n', action: 'init' });
  });

// Keep the document's lang attribute in sync with the active locale.
// Required for screen readers, search engines, browser spell-check, and
// CSS :lang() selectors. Without this, the index.html `<html lang="en">`
// stays English even after the user switches to Spanish — WCAG 3.1.1/3.1.2
// violation. Per msn-docs-internal/05-Engineering/I18N_CONVENTIONS.md.
if (typeof document !== 'undefined') {
  document.documentElement.lang = i18n.language;
  i18n.on('languageChanged', (lng) => {
    document.documentElement.lang = lng;
  });
}

export default i18n;

export type { TFunction } from 'i18next';
export { useTranslation } from 'react-i18next';
