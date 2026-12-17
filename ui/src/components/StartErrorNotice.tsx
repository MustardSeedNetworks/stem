/**
 * A refused start, beside the control that started it. When the daemon
 * refused because no administrator approved the interface (D-STEM-95), the
 * notice offers the approval prompt in place, so the operator approves it
 * here with the password rather than on the host. Approving does not start
 * anything: the operator presses Start again.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { ApiError } from '../lib/apiError';
import { ActionErrorNotice } from './ActionErrorNotice';
import { ApproveInterfaceDialog } from './ApproveInterfaceDialog';

interface StartErrorNoticeProps {
  error: ApiError;
  /** The interface the refused start asked for. */
  interfaceName: string;
  /** The interface is now approved: choose it again, which clears the error. */
  onApproved: (name: string) => void;
}

export function StartErrorNotice({
  error,
  interfaceName,
  onApproved,
}: StartErrorNoticeProps): ReactElement {
  const { t } = useTranslation('settings');
  const [pending, setPending] = useState<string | null>(null);

  if (error.code !== 'interface_not_approved' || interfaceName === '') {
    return <ActionErrorNotice error={error} />;
  }

  return (
    <div className="stack" data-testid="start-error-needs-approval">
      <ActionErrorNotice
        error={{ ...error, hint: t('interface.approveHint', { name: interfaceName }) }}
      />
      <div>
        <Button
          variant="primary"
          onClick={() => setPending(interfaceName)}
          data-testid="start-error-approve"
        >
          {t('interface.approveConfirm', { name: interfaceName })}
        </Button>
      </div>
      <ApproveInterfaceDialog
        name={pending}
        onClose={() => setPending(null)}
        onApproved={(name) => {
          setPending(null);
          onApproved(name);
        }}
      />
    </div>
  );
}
