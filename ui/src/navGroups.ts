/**
 * Sidebar navigation for Stem.
 *
 * The rail follows the stem's role, because a stem runs in one role at a
 * time and the other role's pages have nothing for it to do:
 *   - Reflector: the Reflector page, then Results.
 *   - Test Master: the Tests group (one entry per module), then Devices,
 *     Campaigns and Results directly under it. The Reflector page is a control surface for the
 *     Reflector role only, so a Test Master's rail leaves it out.
 * Both routes stay reachable by URL; each page's RoleGuard offers the switch.
 * The role selector lives in the rail footer's product slot.
 *
 * Item labels resolve from the same pages.{i18nKey}.label keys the page
 * registry uses, and the group label from the same common.sections.* key the
 * page kicker uses, so the rail and the page header cannot disagree.
 */
import type { AppNavGroup } from '@mustardseednetworks/ui-shared/AppNav';
import { productIcons } from '@mustardseednetworks/ui-shared/productIcons';
import { Award, BarChart3, History, ListChecks, Repeat, Settings2, Waves, Zap } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useRole } from './contexts/RoleContext';

export function useNavGroups(): AppNavGroup[] {
  const { t } = useTranslation('pages');
  const { t: tCommon } = useTranslation('common');
  const { role } = useRole();
  const results: AppNavGroup = {
    id: 'results',
    label: '',
    items: [{ path: '/results', label: t('history.label'), icon: History }],
  };
  if (role === 'reflector') {
    return [
      {
        id: 'reflector',
        label: '',
        items: [{ path: '/reflector', label: t('reflector.label'), icon: Repeat }],
      },
      results,
    ];
  }
  return [
    {
      id: 'tests',
      label: tCommon('sections.tests'),
      items: [
        {
          path: '/tests/benchmark',
          label: t('benchmark.label'),
          icon: BarChart3,
        },
        {
          path: '/tests/servicetest',
          label: t('serviceTest.label'),
          icon: Settings2,
        },
        { path: '/tests/trafficgen', label: t('trafficGen.label'), icon: Zap },
        { path: '/tests/measure', label: t('measure.label'), icon: Waves },
        { path: '/tests/certify', label: t('certify.label'), icon: Award },
      ],
    },
    {
      ...results,
      items: [
        { path: '/devices', label: t('devices.label'), icon: productIcons.devices },
        { path: '/campaigns', label: t('campaigns.label'), icon: ListChecks },
        ...results.items,
      ],
    },
  ];
}
