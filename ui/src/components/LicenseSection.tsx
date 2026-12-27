import { Tooltip } from '@mustardseednetworks/ui-shared/Tooltip';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';

/**
 * @fileoverview Stem - License Section Component
 * @description Displays license status and provides activation functionality.
 *              Supports full license activation and 14-day trial mode.
 */

import type { ActionErrorValue } from '@mustardseednetworks/ui-shared/ActionError';
import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { CategoryChip } from '@mustardseednetworks/ui-shared/CategoryChip';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import { useActionError } from '@mustardseednetworks/ui-shared/useActionError';
import type { TFunction } from 'i18next';
import { Clock, Shield } from 'lucide-react';
import type { ReactElement } from 'react';
import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { LICENSE_ENDPOINT, useLicense } from '../contexts/LicenseContext';
import { type ApiError, failureFromResponse, toActionError } from '../lib/apiError';
import { licenseEnd } from '../lib/licenseEnd';
import { licenseReason } from '../lib/licenseReason';
import { authFetch } from '../stores/auth-store';
import type { LicenseStatus } from '../types/generated/license-status';
import { logWarn } from '../utils/logger';
import { ActionErrorNotice } from './ActionErrorNotice';
import { LicenseTerm } from './LicenseNotice';

/**
 * The wire type, generated from the Go DTO rather than re-typed here: the
 * hand-written copy was missing `platform`, `licenseKey` and `message`, and
 * made `expiresAt` required where the DTO omits a zero time (UI-STEM-15).
 */
type LicenseInfo = LicenseStatus;

/** Length of the no-key trial, in days. Interpolated into the copy so the
    number lives in one place rather than in three locale strings. */
const TRIAL_DAYS = 14;

type ActivationResult = { ok: true; message: string } | { ok: false; error: ApiError };

function replyNotJSON(error: unknown): null {
  logWarn('license-reply-not-json', {
    component: 'LicenseSection',
    additionalData: { error: error instanceof Error ? error.message : 'parse failed' },
  });
  return null;
}

/**
 * Reads an activation/trial reply into success or a reason. A refusal is a
 * non-2xx with the daemon's failure body (`field: licenseKey` when the key
 * itself is at fault), and `reason` when there is a known one, which is said in
 * the page's language.
 */
async function readActivation(
  response: Response,
  t: TFunction<['common', 'settings', 'errors']>,
  locale: string,
): Promise<ActivationResult> {
  if (!response.ok) {
    const body = (await response.clone().json().catch(replyNotJSON)) as {
      reason?: unknown;
      expiresAt?: string;
    } | null;
    const error = await failureFromResponse(response);
    const reason = licenseReason(body?.reason);
    return {
      ok: false,
      error: reason
        ? {
            ...error,
            message: t(`errors:license.reason.${reason}.message`, {
              date: body?.expiresAt ? licenseEnd(body.expiresAt, locale) : '',
            }),
            hint: t(`errors:license.reason.${reason}.hint`),
          }
        : error,
    };
  }
  let body: { message?: string } = {};
  try {
    body = (await response.json()) as typeof body;
  } catch (error) {
    replyNotJSON(error);
  }
  return { ok: true, message: body.message ?? '' };
}

function tierName(tier: number, t: TFunction<['common', 'settings', 'errors']>): string {
  switch (tier) {
    case 0:
      return t('settings:license.tiers.invalid');
    case 1:
      return t('settings:license.tiers.reflector');
    case 2:
      return t('settings:license.tiers.professional');
    default:
      return t('settings:license.tiers.unknown');
  }
}

interface LicenseStatusProps {
  licenseInfo: LicenseInfo;
}

/** The state the badge names. */
function stateLabel({
  activated,
  isTrialMode,
  term,
  hint,
}: LicenseInfo):
  | 'trialActive'
  | 'licensed'
  | 'expired'
  | 'trialEnded'
  | 'notInForce'
  | 'notActivated' {
  if (activated) {
    return isTrialMode ? 'trialActive' : 'licensed';
  }
  if (term === 'expired') {
    return 'expired';
  }
  if (isTrialMode) {
    return 'trialEnded';
  }
  return hint ? 'notInForce' : 'notActivated';
}

function LicenseStatusBadge({ licenseInfo }: LicenseStatusProps): ReactElement {
  const { t } = useTranslation(['common', 'settings', 'errors']);
  return (
    <div className="flex items-center gap-2">
      <StatusPill
        tone={licenseInfo.activated ? 'success' : 'warning'}
        label={t(`settings:license.${stateLabel(licenseInfo)}`)}
      />
      {licenseInfo.activated ? (
        <span className="text-sm text-text-muted">{tierName(licenseInfo.tier, t)}</span>
      ) : null}
    </div>
  );
}

function LicenseDetails({ licenseInfo }: LicenseStatusProps): ReactElement | null {
  const { t } = useTranslation(['common', 'settings', 'errors']);
  const locale = useLocale();
  if (!licenseInfo.activated) {
    return null;
  }

  return (
    <dl className="stack-xs border-t border-hairline pt-3 text-sm">
      <div className="flex justify-between">
        <span className="text-text-muted">{t('settings:license.tier')}</span>
        <span className="font-medium">{tierName(licenseInfo.tier, t)}</span>
      </div>
      {licenseInfo.isTrialMode ? (
        <div className="flex justify-between">
          <span className="text-text-muted">{t('settings:license.daysRemaining')}</span>
          <span className="font-medium text-status-warning-strong">
            {licenseInfo.daysRemaining === 1
              ? t('settings:license.lessThanADay')
              : t('settings:license.daysCount', { count: licenseInfo.daysRemaining })}
          </span>
        </div>
      ) : null}
      {licenseInfo.isTrialMode ? null : (
        <div className="flex justify-between">
          <span className="text-text-muted">{t('settings:license.expiresAt')}</span>
          <span className="font-medium">
            {licenseInfo.expiresAt
              ? licenseEnd(licenseInfo.expiresAt, locale)
              : t('settings:license.never')}
          </span>
        </div>
      )}
      {licenseInfo.deviceHash ? (
        <div className="flex justify-between">
          <span className="text-text-muted">{t('settings:license.deviceId')}</span>
          <span className="font-mono text-xs">{licenseInfo.deviceHash.slice(0, 8)}...</span>
        </div>
      ) : null}
    </dl>
  );
}

/** A hint with its commands in the code font: the text font draws `--` as one dash. */
function HintText({ text }: { text: string }): ReactElement {
  const parts = text.split('`').map((part, index) => ({ part, command: index % 2 === 1 }));
  return (
    <p>
      {parts.map(({ part, command }) =>
        command ? (
          <code key={part} className="break-words rounded bg-surface-sunken px-1 font-mono text-xs">
            {part}
          </code>
        ) : (
          part
        ),
      )}
    </p>
  );
}

/** Why the saved license or trial is not in force; LicenseTerm says when one expired. */
function LicenseProblem({ licenseInfo }: LicenseStatusProps): ReactElement | null {
  const { t } = useTranslation(['common', 'settings', 'errors']);
  if (licenseInfo.activated || licenseInfo.term === 'expired' || !licenseInfo.hint) {
    return null;
  }
  const reason = licenseReason(licenseInfo.reason);
  return (
    <div className="stack-xs text-sm" data-testid="license-problem">
      <p>{reason ? t(`errors:license.reason.${reason}.message`) : licenseInfo.message}</p>
      <HintText text={reason ? t(`errors:license.reason.${reason}.hint`) : licenseInfo.hint} />
    </div>
  );
}

function LicenseFeatures({ licenseInfo }: LicenseStatusProps): ReactElement | null {
  const { t } = useTranslation(['common', 'settings', 'errors']);
  if (!licenseInfo.features || licenseInfo.features.length === 0) {
    return null;
  }

  return (
    <div>
      <div className="text-sm text-text-muted mb-2">{t('settings:license.enabledFeatures')}</div>
      <div className="flex flex-wrap gap-tight">
        {licenseInfo.features.map((feature) => (
          <CategoryChip key={feature} label={feature} />
        ))}
      </div>
    </div>
  );
}

interface ActivationFormProps {
  licenseKey: string;
  loading: boolean;
  showTrial: boolean;
  onKeyChange: (value: string) => void;
  onActivate: () => void;
  onStartTrial: () => void;
}

function ActivationForm({
  licenseKey,
  loading,
  showTrial,
  onKeyChange,
  onActivate,
  onStartTrial,
}: ActivationFormProps): ReactElement {
  const { t } = useTranslation(['common', 'settings', 'errors']);
  return (
    <div className="flex flex-col gap-3 border-t border-hairline pt-4">
      <FormField label={t('settings:license.enterKey')}>
        {(control) => (
          <Input
            {...control}
            type="text"
            value={licenseKey}
            onChange={(e: React.ChangeEvent<HTMLInputElement>): void =>
              onKeyChange(e.target.value.trim())
            }
            placeholder="MSN1.<payload>.<signature>"
            className="font-mono"
          />
        )}
      </FormField>

      <Tooltip text={t('settings:license.activateTooltip')}>
        <Button
          variant="primary"
          onClick={onActivate}
          loading={loading}
          disabled={!licenseKey.trim()}
          icon={<Shield className="h-4 w-4" />}
          className="w-full"
        >
          {loading ? t('settings:license.activating') : t('settings:license.activate')}
        </Button>
      </Tooltip>

      {showTrial ? (
        <Tooltip text={t('settings:license.trialTooltip', { days: TRIAL_DAYS })}>
          <Button
            onClick={onStartTrial}
            disabled={loading}
            variant="secondary"
            icon={<Clock className="h-4 w-4" />}
            className="w-full"
          >
            {t('settings:license.startTrialDays', { days: TRIAL_DAYS })}
          </Button>
        </Tooltip>
      ) : null}
    </div>
  );
}

function MessageDisplay({
  error,
  success,
}: {
  error: ActionErrorValue | null;
  success: string | null;
}): ReactElement | null {
  if (!(error || success)) {
    return null;
  }

  return (
    <>
      <ActionErrorNotice error={error} />
      {success ? <Alert tone="success">{success}</Alert> : null}
    </>
  );
}

export function LicenseSection(): ReactElement {
  const { t } = useTranslation(['common', 'settings', 'errors']);
  const locale = useLocale();
  const { refresh } = useLicense();
  const [licenseInfo, setLicenseInfo] = useState<LicenseInfo | null>(null);
  const [licenseKey, setLicenseKey] = useState('');
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [success, setSuccess] = useState<string | null>(null);
  // A refused key or trial stays until the key is edited.
  const { error, setError, clear } = useActionError([licenseKey], { normalise: toActionError });

  const fetchLicenseStatus = useCallback(async (): Promise<void> => {
    try {
      const response = await authFetch(LICENSE_ENDPOINT);
      // An HTML body means the request reached the SPA handler rather than the
      // API: a 200 that is not the license, so it is reported, not parsed.
      const contentType = response.headers.get('content-type') ?? '';
      if (!response.ok) {
        setLoadError(await failureFromResponse(response));
        return;
      }
      if (!contentType.includes('application/json')) {
        setLoadError({
          code: 'internal',
          message: t('settings:license.unreadable'),
          hint: t('settings:license.unreadableHint'),
        });
        return;
      }
      setLicenseInfo(await (response.json() as Promise<LicenseInfo>));
      setLoadError(null);
    } catch (thrown) {
      setLoadError(toActionError(thrown));
    }
  }, [t]);

  useEffect(() => {
    fetchLicenseStatus().catch((thrown: unknown) => setLoadError(toActionError(thrown)));
  }, [fetchLicenseStatus]);

  const submit = async (
    request: () => Promise<Response>,
    afterSuccess: () => void,
  ): Promise<void> => {
    setLoading(true);
    clear();
    setSuccess(null);
    try {
      const result = await readActivation(await request(), t, locale);
      if (result.ok) {
        setSuccess(result.message);
        afterSuccess();
        await Promise.all([fetchLicenseStatus(), refresh()]);
      } else {
        setError(result.error);
      }
    } catch (thrown) {
      setError(toActionError(thrown));
    } finally {
      setLoading(false);
    }
  };

  const handleActivate = async (): Promise<void> => {
    if (!licenseKey.trim()) {
      setError({ code: 'invalid_input', message: t('errors:license.keyRequired') });
      return;
    }
    await submit(
      () =>
        authFetch(`${LICENSE_ENDPOINT}/activate`, {
          method: 'POST',
          body: JSON.stringify({ licenseKey }),
        }),
      () => setLicenseKey(''),
    );
  };

  const handleStartTrial = async (): Promise<void> => {
    await submit(
      () => authFetch(`${LICENSE_ENDPOINT}/trial`, { method: 'POST' }),
      () => undefined,
    );
  };

  // A license that ends soon can be renewed before its end.
  const showActivationForm =
    !licenseInfo?.activated || licenseInfo.isTrialMode || licenseInfo.term !== 'active';

  return (
    <Card title={t('settings:license.sectionTitle')} data-testid="license-section">
      <div className="stack-lg">
        {licenseInfo ? (
          <div className="stack">
            <LicenseStatusBadge licenseInfo={licenseInfo} />
            <LicenseTerm status={licenseInfo} />
            <LicenseProblem licenseInfo={licenseInfo} />
            <LicenseDetails licenseInfo={licenseInfo} />
            <LicenseFeatures licenseInfo={licenseInfo} />
          </div>
        ) : loadError ? (
          <ActionErrorNotice error={loadError} wrapperTestId="license-load-error" />
        ) : (
          <div className="text-sm text-text-muted">{t('settings:license.loading')}</div>
        )}

        {showActivationForm ? (
          <ActivationForm
            licenseKey={licenseKey}
            loading={loading}
            showTrial={licenseInfo?.trialAvailable === true}
            onKeyChange={setLicenseKey}
            onActivate={handleActivate}
            onStartTrial={handleStartTrial}
          />
        ) : null}

        <MessageDisplay error={error} success={success} />
      </div>
    </Card>
  );
}
