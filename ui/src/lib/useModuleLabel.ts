import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';

/**
 * The daemon names a result's module by its id (`benchmark`, `servicetest`,
 * …); the operator knows it by the rail label. Ids the rail has no page for
 * read as sent; a result that names none reads as empty, and one that names
 * several (`benchmark, measure`) reads as each of their labels.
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
      return moduleId
        .split(', ')
        .map((id) => {
          const key = PAGE_KEY[id];
          return key ? t(`${key}.label` as never) : id;
        })
        .join(', ');
    },
    [t],
  );
}
