import { useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';
import { RUNS_QUERY_KEY } from '../lib/runHistory';

/**
 * Reads the run history again when a run ends. Called once, high in the tree,
 * so the History page is already up to date when it is opened. `completedAt`
 * is the daemon's stamp on the last ended run.
 */
export function useRefreshRunHistory(completedAt: string | undefined): void {
  const client = useQueryClient();
  useEffect(() => {
    if (completedAt) {
      void client.invalidateQueries({ queryKey: RUNS_QUERY_KEY });
    }
  }, [client, completedAt]);
}
