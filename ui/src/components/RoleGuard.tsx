/**
 * RoleGuard — page-level banner that surfaces a role mismatch.
 *
 * Used at the top of each module page. If the current stem role does
 * not match `requires`, the children are still rendered (we don't hide
 * page content) but a banner is shown explaining the mismatch with an
 * inline action to switch roles. Clicking the action pops the same
 * ConfirmDialog used by the header RoleChip.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { ConfirmDialog } from '@mustardseednetworks/ui-shared/ConfirmDialog';
import { type ReactNode, useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type StemRole, useRole } from '../contexts/RoleContext';

interface RoleGuardProps {
  requires: StemRole;
  /** Module display name interpolated into the banner message. */
  moduleName?: string;
  /**
   * Another banner on the page already tells the operator what to do. Two
   * stacked banners that name different roles read as a contradiction, so the
   * role advice yields to the more specific one.
   */
  superseded?: boolean;
  children: ReactNode;
}

export function RoleGuard({ requires, moduleName, superseded, children }: RoleGuardProps) {
  const { t } = useTranslation();
  const { role, setRole } = useRole();
  const [confirmOpen, setConfirmOpen] = useState(false);

  const handleSwitchClick = useCallback((): void => {
    setConfirmOpen(true);
  }, []);

  const handleConfirm = useCallback((): void => {
    setRole(requires);
    setConfirmOpen(false);
  }, [requires, setRole]);

  const handleCancel = useCallback((): void => {
    setConfirmOpen(false);
  }, []);

  if (role === requires || superseded === true) {
    return <>{children}</>;
  }

  const bannerMessage =
    requires === 'test_master'
      ? t('role.guard.needTestMaster', {
          module: moduleName ?? t('role.testMaster'),
          defaultValue: `This stem is currently configured as Reflector. Switch to Test Master to run ${moduleName ?? 'this module'}.`,
        })
      : t('role.guard.needReflector');

  const confirmTitleKey =
    requires === 'test_master'
      ? 'role.confirm.toTestMaster.title'
      : 'role.confirm.toReflector.title';
  const confirmMessageKey =
    requires === 'test_master'
      ? 'role.confirm.toTestMaster.message'
      : 'role.confirm.toReflector.message';

  return (
    <>
      <Alert
        tone="warning"
        live="polite"
        data-testid="role-guard-banner"
        action={
          <Button variant="secondary" size="xs" onClick={handleSwitchClick}>
            {t('role.guard.switchAction')}
          </Button>
        }
      >
        {bannerMessage}
      </Alert>

      <ConfirmDialog
        open={confirmOpen}
        onConfirm={handleConfirm}
        onCancel={handleCancel}
        title={t(confirmTitleKey)}
        message={t(confirmMessageKey)}
        confirmLabel={t('role.confirm.confirmLabel')}
        cancelLabel={t('buttons.cancel')}
        closeLabel={t('buttons.close')}
        variant="primary"
      />

      {children}
    </>
  );
}

export default RoleGuard;
