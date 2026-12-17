/**
 * TrustCertificate — downloads Stem's certificate for the computer the
 * browser runs on, which installs it with the person approving there. Nothing
 * runs on the Stem host, so it works from any browser, before or after sign-in.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, throwIfFailed, toActionError } from '../lib/apiError';
import { ActionErrorNotice } from './ActionErrorNotice';

type Format = 'macos' | 'crt';

const FILE_NAMES: Record<Format, string> = { macos: 'stem.mobileconfig', crt: 'stem.crt' };

export const CERTIFICATE_ENDPOINT = '/api/v1/certificate';

async function saveCertificate(format: Format): Promise<void> {
  const response = await throwIfFailed(
    await fetch(`${CERTIFICATE_ENDPOINT}?format=${format}`, { cache: 'no-store' }),
  );
  const url = URL.createObjectURL(await response.blob());
  const link = document.createElement('a');
  link.href = url;
  link.download = FILE_NAMES[format];
  document.body.appendChild(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
}

export function TrustCertificate(): ReactElement {
  const { t } = useTranslation('settings');
  const [busy, setBusy] = useState<Format | null>(null);
  const [error, setError] = useState<ApiError | null>(null);
  // The certificate goes on the browser's own computer; lead with its form.
  const onMac = /Macintosh|Mac OS X/.test(navigator.userAgent);

  const download = async (format: Format): Promise<void> => {
    setBusy(format);
    setError(null);
    try {
      await saveCertificate(format);
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="stack-sm" data-testid="trust-certificate">
      <p className="text-xs text-text-muted">{t('trustCertificate.what')}</p>
      <div className="flex flex-wrap gap-2">
        <Button
          variant={onMac ? 'primary' : 'secondary'}
          size="sm"
          loading={busy === 'macos'}
          disabled={busy !== null}
          onClick={() => void download('macos')}
          data-testid="trust-certificate-macos"
        >
          {t('trustCertificate.downloadMacos')}
        </Button>
        <Button
          variant={onMac ? 'secondary' : 'primary'}
          size="sm"
          loading={busy === 'crt'}
          disabled={busy !== null}
          onClick={() => void download('crt')}
          data-testid="trust-certificate-crt"
        >
          {t('trustCertificate.downloadCrt')}
        </Button>
      </div>
      <ul className="list-disc space-y-0.5 pl-5 text-xs text-text-muted">
        <li>{t('trustCertificate.stepsMacos')}</li>
        <li>{t('trustCertificate.stepsWindows')}</li>
        <li>{t('trustCertificate.stepsLinux')}</li>
      </ul>
      <ActionErrorNotice error={error} wrapperTestId="trust-certificate-error" />
    </div>
  );
}
