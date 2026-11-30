import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';

/**
 * The daemon names a result's module by its id (`benchmark`, `servicetest`,
 * …); the operator knows it by the rail label. Ids the rail has no page for
 * (`orchestrator`) read as sent; a result that names none reads as empty.
 */
const PAGE_KEY: Readonly<Record<string, string>> = {
  reflector: 'reflector',
  benchmark: 'benchmark',
  servicetest: 'serviceTest',
  trafficgen: 'trafficGen',
  measure: 'measure',
  certify: 'certify',
};

export function useModuleLabel(): (moduleId: string | undefined) => string {
  const { t } = useTranslation('pages');
  return useCallback(
    (moduleId: string | undefined): string => {
      if (moduleId === undefined) {
        return '';
      }
      const key = PAGE_KEY[moduleId];
      return key ? t(`${key}.label` as never) : moduleId;
    },
    [t],
  );
}
