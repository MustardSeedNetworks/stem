/**
 * TrustCertificate — the fleet's TrustCertificate with Stem's certificate
 * route and copy. The file goes to the computer the browser runs on, which
 * installs it with the person approving there; nothing runs on the Stem host,
 * so it works from any browser, before or after sign-in.
 */

import {
  type CertificateFile,
  type CertificateFormat,
  TrustCertificate as SharedTrustCertificate,
} from '@mustardseednetworks/ui-shared/TrustCertificate';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { throwIfFailed, toActionError } from '../lib/apiError';
import { ActionErrorNotice } from './ActionErrorNotice';

const FILE_NAMES: Record<CertificateFormat, string> = {
  macos: 'stem.mobileconfig',
  crt: 'stem.crt',
};

export const CERTIFICATE_ENDPOINT = '/api/v1/certificate';

async function fetchCertificate(format: CertificateFormat): Promise<CertificateFile> {
  const response = await throwIfFailed(
    await fetch(`${CERTIFICATE_ENDPOINT}?format=${format}`, { cache: 'no-store' }),
  );
  return { blob: await response.blob(), filename: FILE_NAMES[format] };
}

export function TrustCertificate(): ReactElement {
  const { t } = useTranslation('settings');
  return (
    <SharedTrustCertificate
      labels={{
        what: t('trustCertificate.what'),
        downloadMacos: t('trustCertificate.downloadMacos'),
        downloadCrt: t('trustCertificate.downloadCrt'),
        stepsMacos: t('trustCertificate.stepsMacos'),
        stepsWindows: t('trustCertificate.stepsWindows'),
        stepsLinux: t('trustCertificate.stepsLinux'),
      }}
      fetchCertificate={fetchCertificate}
      renderError={(error) => (
        <ActionErrorNotice error={toActionError(error)} wrapperTestId="trust-certificate-error" />
      )}
    />
  );
}
