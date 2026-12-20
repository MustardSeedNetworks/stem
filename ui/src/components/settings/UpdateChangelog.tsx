/**
 * The release notes between the running version and the newer release the
 * last check found. The daemon fetches them once per release. They are the
 * source's unsigned text, so they render as text, never as HTML.
 */

import { type ReactElement, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, failureFromResponse, toActionError } from '../../lib/apiError';
import { authFetch } from '../../stores/auth-store';
import type { UpdateChangelog as Changelog } from '../../types/generated/update-changelog';
import { ActionErrorNotice } from '../ActionErrorNotice';

export const UPDATE_CHANGELOG_ENDPOINT = '/api/v1/update/changelog';

interface UpdateChangelogProps {
  /** The newer release; the notes load again when it changes. */
  target: string;
}

export function UpdateChangelog({ target }: UpdateChangelogProps): ReactElement {
  const { t } = useTranslation('settings');
  const [changelog, setChangelog] = useState<Changelog | null>(null);
  const [error, setError] = useState<ApiError | null>(null);

  useEffect(() => {
    let current = true;
    setChangelog(null);
    setError(null);
    const load = async (): Promise<void> => {
      try {
        const response = await authFetch(UPDATE_CHANGELOG_ENDPOINT);
        if (!response.ok) {
          const failure = await failureFromResponse(response);
          if (current) setError(failure);
          return;
        }
        const body = (await response.json()) as Changelog;
        if (current) setChangelog(body);
      } catch (thrown) {
        if (current) setError(toActionError(thrown));
      }
    };
    void load();
    return () => {
      current = false;
    };
  }, [target]);

  return (
    <section className="stack-sm" data-testid="settings-update-changelog">
      <h4 className="text-sm font-semibold">{t('update.changelog')}</h4>
      {error ? (
        <ActionErrorNotice error={error} wrapperTestId="settings-update-changelog-error" />
      ) : changelog === null ? (
        <p className="text-sm text-text-muted">{t('update.changelogLoading')}</p>
      ) : changelog.notes.length === 0 ? (
        <p className="text-sm text-text-muted">{t('update.changelogNone')}</p>
      ) : (
        <ol className="stack-sm max-h-64 overflow-y-auto">
          {changelog.notes.map((note) => (
            <li key={note.tag} data-testid="settings-update-changelog-release">
              <p className="text-sm font-medium">{note.tag}</p>
              <pre className="whitespace-pre-wrap break-words font-sans text-xs text-text-secondary">
                {note.body}
              </pre>
              {note.truncated ? (
                <p className="text-xs text-text-muted">{t('update.changelogTruncated')}</p>
              ) : null}
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}
