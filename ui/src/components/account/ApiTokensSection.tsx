/**
 * Settings > Account > API tokens: the tokens in force, a way to create one
 * and to revoke one. Without a Pro licence the ones left can still be seen and
 * revoked.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { ConfirmDialog } from '@mustardseednetworks/ui-shared/ConfirmDialog';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useLicense } from '../../contexts/LicenseContext';
import { type ApiError, toActionError } from '../../lib/apiError';
import {
  type ApiToken,
  fetchTokens,
  isExpired,
  revokeToken,
  TOKENS_QUERY_KEY,
} from '../../lib/apiTokens';
import { ActionErrorNotice } from '../ActionErrorNotice';
import { CreateTokenDialog } from './CreateTokenDialog';

const FEATURE = 'api_tokens';

export function ApiTokensSection(): ReactElement {
  const { t } = useTranslation(['settings', 'common']);
  const { hasFeature, loading: licenseLoading } = useLicense();
  const client = useQueryClient();
  const tokens = useQuery({
    queryKey: TOKENS_QUERY_KEY,
    queryFn: ({ signal }) => fetchTokens(signal),
    refetchOnMount: 'always',
  });
  const [creating, setCreating] = useState(false);
  const [revoking, setRevoking] = useState<ApiToken | null>(null);
  const [error, setError] = useState<ApiError | null>(null);

  const licensed = hasFeature(FEATURE);
  const list = tokens.data?.tokens ?? [];
  const full = tokens.data !== undefined && list.length >= tokens.data.limit;
  const refresh = (): Promise<void> => client.invalidateQueries({ queryKey: TOKENS_QUERY_KEY });

  const revoke = async (token: ApiToken): Promise<void> => {
    setRevoking(null);
    setError(null);
    try {
      await revokeToken(token.id);
    } catch (err) {
      setError(toActionError(err));
    }
    await refresh();
  };

  return (
    <Card
      title={t('settings:tokens.title')}
      data-testid="settings-api-tokens"
      headerAction={
        <Button
          size="sm"
          onClick={() => setCreating(true)}
          disabled={!licensed || full || !tokens.isSuccess}
          data-testid="token-create"
        >
          {t('settings:tokens.create')}
        </Button>
      }
    >
      <div className="stack">
        <p className="text-sm text-text-secondary">{t('settings:tokens.what')}</p>
        {licensed || licenseLoading ? null : (
          <p className="text-sm text-text-secondary" data-testid="tokens-need-pro">
            {t('settings:tokens.needsPro')}
          </p>
        )}
        {full ? (
          <p className="text-sm text-text-secondary">
            {t('settings:tokens.full', { count: tokens.data?.limit })}
          </p>
        ) : null}
        <ActionErrorNotice
          error={tokens.error ? toActionError(tokens.error) : error}
          wrapperTestId="tokens-error"
        />
        {tokens.isSuccess && list.length === 0 ? (
          <p className="text-sm text-text-muted">{t('settings:tokens.none')}</p>
        ) : null}
        <ul className="divide-y divide-hairline">
          {list.map((token) => (
            <TokenRow key={token.id} token={token} onRevoke={() => setRevoking(token)} />
          ))}
        </ul>
      </div>
      {creating ? (
        <CreateTokenDialog
          onClose={() => setCreating(false)}
          onCreated={() => {
            setError(null);
            void refresh();
          }}
        />
      ) : null}
      <ConfirmDialog
        open={revoking !== null}
        title={t('settings:tokens.revokeTitle', { name: revoking?.name ?? '' })}
        message={t('settings:tokens.revokeMessage')}
        confirmLabel={t('settings:tokens.revoke')}
        cancelLabel={t('common:buttons.cancel')}
        closeLabel={t('common:buttons.close')}
        onCancel={() => setRevoking(null)}
        onConfirm={() => {
          if (revoking) void revoke(revoking);
        }}
      />
    </Card>
  );
}

function TokenRow({ token, onRevoke }: { token: ApiToken; onRevoke: () => void }): ReactElement {
  const { t, i18n } = useTranslation('settings');
  const day = (iso: string): string => new Date(iso).toLocaleDateString(i18n.language);
  return (
    <li
      className="flex flex-wrap items-center gap-default py-2"
      data-testid={`token-row-${token.id}`}
    >
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-center gap-2">
          <span className="break-words font-medium text-text-primary">{token.name}</span>
          <StatusPill
            tone="unknown"
            label={token.scope === 'run' ? t('tokens.scopeRun') : t('tokens.scopeRead')}
          />
          {isExpired(token) ? <StatusPill tone="error" label={t('tokens.expired')} /> : null}
        </p>
        <p className="text-sm text-text-muted">
          <span className="figure">{token.hint}…</span> ·{' '}
          {t('tokens.createdOn', { date: day(token.createdAt) })} ·{' '}
          {token.expiresAt
            ? t('tokens.expiresOn', { date: day(token.expiresAt) })
            : t('tokens.expiryNever')}{' '}
          ·{' '}
          {token.lastUsedAt
            ? t('tokens.lastUsed', { date: day(token.lastUsedAt) })
            : t('tokens.neverUsed')}
        </p>
      </div>
      <Button
        size="sm"
        variant="destructive"
        onClick={onRevoke}
        aria-label={t('tokens.revokeNamed', { name: token.name })}
        data-testid={`token-revoke-${token.id}`}
      >
        {t('tokens.revoke')}
      </Button>
    </li>
  );
}
