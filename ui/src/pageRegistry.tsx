/**
 * Page registry — declarative route table for Stem.
 *
 * The landing route follows the role (landingPath): a Reflector stem lands
 * on the Reflector page, a Test Master on the first test page. Heavy test
 * config forms are lazy-loaded so the initial chunk only carries the
 * reflector view.
 *
 * The header a page wears is rendered centrally by AppShell from this
 * table, not by the page itself — one edit per route, and page bodies
 * can't drift from the nav label the way hand-rolled headers did. The
 * title is the nav label, so there is no separate title copy to drift.
 */
import { lazyPage } from '@mustardseednetworks/ui-shared/lazyPage';
import type { ComponentType } from 'react';
import { useTranslation } from 'react-i18next';
import type { HelpTab } from './components/HelpDrawer';
import type { StemRole } from './contexts/RoleContext';
import type { GlossaryId, TestHelpId } from './data/help/types';
import type { TestGroup } from './lib/testGroups';
// Eager — the Reflector role's landing page.
import { ReflectorPage } from './pages/ReflectorPage';

const BenchmarkPage = lazyPage(() => import('./pages/BenchmarkPage').then((m) => m.BenchmarkPage));
const ServiceTestPage = lazyPage(() =>
  import('./pages/ServiceTestPage').then((m) => m.ServiceTestPage),
);
const TrafficGenPage = lazyPage(() =>
  import('./pages/TrafficGenPage').then((m) => m.TrafficGenPage),
);
const MeasurePage = lazyPage(() => import('./pages/MeasurePage').then((m) => m.MeasurePage));
const CertifyPage = lazyPage(() => import('./pages/CertifyPage').then((m) => m.CertifyPage));
const CampaignsPage = lazyPage(() => import('./pages/CampaignsPage').then((m) => m.CampaignsPage));
const DevicesPage = lazyPage(() => import('./pages/DevicesPage').then((m) => m.DevicesPage));
const HistoryPage = lazyPage(() => import('./pages/HistoryPage').then((m) => m.HistoryPage));

/**
 * PageConfig is one entry in the route table, resolved at render time
 * via usePages() — label and description are translations of the
 * corresponding pages.{i18nKey}.* keys.
 */
export interface PageConfig {
  path: string;
  help: { initialTab: HelpTab; initialTestId?: TestHelpId; initialGlossaryId?: GlossaryId };
  /** The nav label, and the page title: the same string the user clicked. */
  label: string;
  /**
   * Kicker above the title: the rail group the page sits under, empty for a
   * page with no group. Derived, never its own copy, so the kicker and the
   * rail cannot disagree.
   */
  kicker: string;
  /** The rail group the page sits under, when it has one: the middle breadcrumb. */
  section?: 'tests';
  description: string;
  component: ComponentType;
  /**
   * The standards a test page configures and runs. Present means the page
   * carries the run controls under its header, and Start runs only these.
   */
  testGroups?: readonly TestGroup[];
}

/**
 * PageI18nKey is the closed set of pages.* namespaces that carry a
 * matching {label,description} pair. Kept strict so adding a
 * new route forces a corresponding locale entry.
 */
type PageI18nKey =
  | 'reflector'
  | 'benchmark'
  | 'serviceTest'
  | 'trafficGen'
  | 'measure'
  | 'certify'
  | 'campaigns'
  | 'devices'
  | 'history';

/**
 * PageDef is the static, language-agnostic definition. The matching
 * translation lives at pages.{i18nKey}.{label,description} in
 * internal/i18n/locales/{en,es}/pages.json.
 */
interface PageDef {
  path: string;
  help: PageConfig['help'];
  i18nKey: PageI18nKey;
  section?: PageConfig['section'];
  component: ComponentType;
  testGroups?: PageConfig['testGroups'];
}

const staticPages: PageDef[] = [
  {
    path: '/reflector',
    help: { initialTab: 'glossary', initialGlossaryId: 'reflector' },
    i18nKey: 'reflector',
    component: ReflectorPage,
  },
  {
    path: '/tests/benchmark',
    section: 'tests',
    help: { initialTab: 'tests', initialTestId: 'rfc2544_throughput' },
    i18nKey: 'benchmark',
    component: BenchmarkPage,
    testGroups: ['rfc2544'],
  },
  {
    path: '/tests/servicetest',
    section: 'tests',
    help: { initialTab: 'tests', initialTestId: 'y1564_config' },
    i18nKey: 'serviceTest',
    component: ServiceTestPage,
    testGroups: ['y1564'],
  },
  {
    path: '/tests/trafficgen',
    section: 'tests',
    help: { initialTab: 'tests', initialTestId: 'custom_stream' },
    i18nKey: 'trafficGen',
    component: TrafficGenPage,
    testGroups: ['trafficgen'],
  },
  {
    path: '/tests/measure',
    section: 'tests',
    help: { initialTab: 'tests', initialTestId: 'udp_probe' },
    i18nKey: 'measure',
    component: MeasurePage,
    testGroups: ['probe'],
  },
  {
    path: '/tests/certify',
    section: 'tests',
    help: { initialTab: 'tests', initialTestId: 'tsn_latency' },
    i18nKey: 'certify',
    component: CertifyPage,
    testGroups: ['rfc2889', 'rfc6349', 'twoWay', 'pathCheck', 'tsn'],
  },
  {
    path: '/devices',
    help: { initialTab: 'glossary', initialGlossaryId: 'devices' },
    i18nKey: 'devices',
    component: DevicesPage,
  },
  {
    path: '/campaigns',
    help: { initialTab: 'glossary', initialGlossaryId: 'campaigns' },
    i18nKey: 'campaigns',
    component: CampaignsPage,
  },
  {
    path: '/results',
    help: { initialTab: 'glossary', initialGlossaryId: 'history' },
    i18nKey: 'history',
    component: HistoryPage,
  },
];

/**
 * usePages returns the route table with label, kicker and description
 * resolved against the active locale. A hook rather than a const so
 * react-i18next's languageChanged event re-renders consumers.
 */
export function usePages(): PageConfig[] {
  const { t } = useTranslation('pages');
  const { t: tCommon } = useTranslation('common');
  return staticPages.map((p) => ({
    path: p.path,
    help: p.help,
    label: t(`${p.i18nKey}.label`),
    kicker: p.section ? tCommon(`sections.${p.section}`) : '',
    section: p.section,
    description: t(`${p.i18nKey}.description`),
    component: p.component,
    testGroups: p.testGroups,
  }));
}

/** Where `/` sends a stem in this role: the first page its rail offers. */
export function landingPath(role: StemRole): string {
  return role === 'reflector' ? '/reflector' : '/tests/benchmark';
}
