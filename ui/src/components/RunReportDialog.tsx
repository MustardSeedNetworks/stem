/**
 * The choices for a PDF report: language, paper and the job details to
 * print. The daemon makes and signs the file; nothing typed here is kept but the
 * paper size, in this browser. Without Pro it says how to get it.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Modal } from '@mustardseednetworks/ui-shared/Modal';
import { Select } from '@mustardseednetworks/ui-shared/Select';
import { type JSX, useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useLicense } from '../contexts/LicenseContext';
import { languages } from '../i18n';
import { type ApiError, toActionError } from '../lib/apiError';
import {
  downloadReport,
  MAX_JOB_DETAIL,
  REPORTS_FEATURE,
  rememberedPaper,
  rememberPaper,
} from '../lib/runReport';
import type { RunReportRequest } from '../types/generated/run-report-request';
import { ActionErrorNotice } from './ActionErrorNotice';

const JOB_DETAILS = ['customer', 'site', 'circuit', 'technician'] as const;

interface RunReportDialogProps {
  /** The report to make: the URL that answers it. */
  endpoint: string;
  /** What it is a report of, in words: which test, and when. */
  subject: string;
  onClose: () => void;
}

export function RunReportDialog({ endpoint, subject, onClose }: RunReportDialogProps): JSX.Element {
  const { t, i18n } = useTranslation(['pages', 'common']);
  const { hasFeature, loading, status } = useLicense();
  const [request, setRequest] = useState<RunReportRequest>(() => ({
    language: i18n.resolvedLanguage === 'es' ? 'es' : 'en',
    paper: rememberedPaper(),
  }));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const errorId = useId();
  const refused = JOB_DETAILS.find((detail) => detail === error?.field);
  const refusedInput = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (refused && error) {
      refusedInput.current?.focus();
    }
  }, [refused, error]);
  // A status that is not known is no reason to refuse; the daemon decides.
  const needsPro = !loading && status !== null && !hasFeature(REPORTS_FEATURE);

  const create = async (): Promise<void> => {
    if (busy || needsPro) {
      return;
    }
    setBusy(true);
    setError(null);
    rememberPaper(request.paper);
    try {
      await downloadReport(endpoint, request);
      onClose();
    } catch (thrown) {
      setError(toActionError(thrown));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={true}
      onClose={onClose}
      title={t('pages:history.report.title')}
      closeLabel={t('common:buttons.close')}
      busy={busy}
      closeOnBackdrop={false}
      data-testid="run-report-dialog"
      footer={
        <>
          <Button onClick={onClose} disabled={busy}>
            {t('common:buttons.cancel')}
          </Button>
          <Button
            variant="primary"
            onClick={(): void => void create()}
            loading={busy}
            disabled={needsPro}
            data-testid="run-report-create"
          >
            {t('pages:history.report.create')}
          </Button>
        </>
      }
    >
      <form
        className="stack"
        onSubmit={(event): void => {
          event.preventDefault();
          void create();
        }}
      >
        <p className="font-medium text-text-primary" data-testid="run-report-subject">
          {subject}
        </p>
        <p>{t('pages:history.report.intro')}</p>
        {needsPro ? (
          <Alert
            tone="info"
            title={t('pages:history.report.needsPro')}
            data-testid="run-report-needs-pro"
          >
            {t('pages:history.report.needsProHint')}
          </Alert>
        ) : null}
        <FormField label={t('pages:history.report.language')}>
          {(control) => (
            <Select
              {...control}
              value={request.language}
              disabled={busy}
              onChange={(event): void =>
                setRequest({ ...request, language: event.target.value === 'es' ? 'es' : 'en' })
              }
              data-testid="run-report-language"
            >
              {languages.map(({ code, nativeLabel }) => (
                <option key={code} value={code}>
                  {nativeLabel}
                </option>
              ))}
            </Select>
          )}
        </FormField>
        <FormField label={t('pages:history.report.paper')}>
          {(control) => (
            <Select
              {...control}
              value={request.paper}
              disabled={busy}
              onChange={(event): void =>
                setRequest({ ...request, paper: event.target.value === 'a4' ? 'a4' : 'letter' })
              }
              data-testid="run-report-paper"
            >
              <option value="letter">{t('pages:history.report.letter')}</option>
              <option value="a4">A4</option>
            </Select>
          )}
        </FormField>
        <p className="text-sm text-text-muted">{t('pages:history.report.jobHint')}</p>
        {JOB_DETAILS.map((detail) => (
          <FormField key={detail} label={t(`pages:history.report.${detail}`)}>
            {(control) => (
              <Input
                {...control}
                {...(refused === detail
                  ? { ref: refusedInput, 'aria-invalid': true, 'aria-describedby': errorId }
                  : {})}
                value={request[detail] ?? ''}
                maxLength={MAX_JOB_DETAIL}
                autoComplete="off"
                disabled={busy}
                onChange={(event): void => setRequest({ ...request, [detail]: event.target.value })}
                data-testid={`run-report-${detail}`}
              />
            )}
          </FormField>
        ))}
        <div id={errorId}>
          <ActionErrorNotice error={error} wrapperTestId="run-report-error" />
        </div>
      </form>
    </Modal>
  );
}
