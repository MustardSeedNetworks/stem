/**
 * Campaigns: one test plan run against several saved devices, one after the
 * other. The daemon runs them, so no browser has to be open.
 */

import type { StatusTone } from '@mustardseednetworks/ui-shared/StatusPill';
import type { TFunction } from 'i18next';
import { authFetch } from '../stores/auth-store';
import type { Campaign, DeviceResult as CampaignDevice } from '../types/generated/campaign';
import type { CampaignList, Summary as CampaignSummary } from '../types/generated/campaign-list';
import { throwIfFailed } from './apiError';

export type { Campaign, CampaignDevice, CampaignList, CampaignSummary };

export const CAMPAIGNS_ENDPOINT = '/api/v1/campaigns';
export const CAMPAIGNS_QUERY_KEY = ['campaigns'] as const;

export interface CampaignPlan {
  deviceIds: string[];
  interface: string;
  tests: { testType: string; config: Record<string, unknown> | undefined }[];
  /** When to start; absent is now. */
  startAt?: string;
}

export const campaignPath = (id: string): string =>
  `${CAMPAIGNS_ENDPOINT}/${encodeURIComponent(id)}`;

/**
 * How long something took, from the daemon's own two times, as `m:ss` or
 * `h:mm:ss`. Undefined until it has ended: a browser's clock may be another.
 */
export function timeTaken(startedAt?: string, endedAt?: string): string | undefined {
  if (!startedAt || !endedAt) {
    return undefined;
  }
  const seconds = Math.round((new Date(endedAt).getTime() - new Date(startedAt).getTime()) / 1000);
  if (seconds < 0) {
    return undefined;
  }
  const pad = (n: number): string => String(n).padStart(2, '0');
  const minutes = Math.floor(seconds / 60);
  return minutes < 60
    ? `${minutes}:${pad(seconds % 60)}`
    : `${Math.floor(minutes / 60)}:${pad(minutes % 60)}:${pad(seconds % 60)}`;
}

/** Whether the campaign is still to come or running, so it will change. */
export function isOpen(campaign: Pick<CampaignSummary, 'status'>): boolean {
  return campaign.status === 'scheduled' || campaign.status === 'running';
}

export async function fetchCampaigns(signal?: AbortSignal): Promise<CampaignList> {
  const response = await throwIfFailed(
    await authFetch(CAMPAIGNS_ENDPOINT, signal ? { signal } : {}),
  );
  return (await response.json()) as CampaignList;
}

export async function fetchCampaign(id: string, signal?: AbortSignal): Promise<Campaign> {
  const response = await throwIfFailed(await authFetch(campaignPath(id), signal ? { signal } : {}));
  return (await response.json()) as Campaign;
}

export async function startCampaign(plan: CampaignPlan): Promise<Campaign> {
  const response = await throwIfFailed(
    await authFetch(CAMPAIGNS_ENDPOINT, { method: 'POST', body: JSON.stringify(plan) }),
  );
  return (await response.json()) as Campaign;
}

export async function cancelCampaign(id: string): Promise<void> {
  await throwIfFailed(await authFetch(`${campaignPath(id)}/cancel`, { method: 'POST' }));
}

export async function deleteCampaign(id: string): Promise<void> {
  await throwIfFailed(await authFetch(campaignPath(id), { method: 'DELETE' }));
}

type Outcome = { tone: StatusTone; label: string };

function verdictOutcome(
  t: TFunction<['pages', 'common']>,
  verdict: CampaignSummary['verdict'],
): Outcome {
  switch (verdict) {
    case 'pass':
      return { tone: 'success', label: t('common:status.passed') };
    case 'fail':
      return { tone: 'error', label: t('common:status.failed') };
    case 'error':
      return { tone: 'error', label: t('pages:campaigns.notPassed') };
    default:
      return { tone: 'unknown', label: t('common:status.inconclusive') };
  }
}

/** How a campaign reads. Only one that ended with a pass is a pass. */
export function campaignOutcome(
  t: TFunction<['pages', 'common']>,
  { status, verdict }: Pick<CampaignSummary, 'status' | 'verdict'>,
): Outcome {
  switch (status) {
    case 'completed':
      return verdictOutcome(t, verdict);
    case 'running':
      return { tone: 'info', label: t('common:status.running') };
    case 'scheduled':
      return { tone: 'info', label: t('pages:campaigns.status.scheduled') };
    case 'missed':
      return { tone: 'warning', label: t('pages:campaigns.status.missed') };
    case 'cancelled':
      return { tone: 'warning', label: t('common:status.cancelled') };
    case 'interrupted':
      return { tone: 'warning', label: t('pages:campaigns.status.interrupted') };
  }
}

/** How one device of a campaign reads. Only a tested device can have passed. */
export function deviceOutcome(
  t: TFunction<['pages', 'common']>,
  { state, verdict }: Pick<CampaignDevice, 'state' | 'verdict'>,
): Outcome {
  switch (state) {
    case 'tested':
      return verdict === 'error'
        ? { tone: 'error', label: t('common:status.error') }
        : verdictOutcome(t, verdict);
    case 'waiting':
      return { tone: 'unknown', label: t('common:status.waiting') };
    case 'probing':
      return { tone: 'info', label: t('pages:campaigns.state.probing') };
    case 'testing':
      return { tone: 'info', label: t('pages:campaigns.state.testing') };
    case 'no_answer':
      return { tone: 'error', label: t('pages:devices.noAnswer') };
    case 'failed':
      return { tone: 'error', label: t('pages:campaigns.state.failed') };
    case 'interrupted':
      return { tone: 'warning', label: t('pages:campaigns.status.interrupted') };
    case 'not_run':
      return { tone: 'unknown', label: t('pages:campaigns.state.notRun') };
  }
}
