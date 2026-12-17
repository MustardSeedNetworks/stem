/**
 * Settings > Daemon > Interfaces: every host interface and whether Stem may
 * send test traffic on it (D-STEM-95). An administrator approves one here,
 * confirmed with the password, before any test or the reflector uses it.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import type { ReactElement } from 'react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useAppContext } from '../../contexts/AppContext';
import { ApproveInterfaceDialog } from '../ApproveInterfaceDialog';

export function InterfacesSection(): ReactElement {
  const { t } = useTranslation('settings');
  const { interfaces, onRefresh } = useAppContext();
  const [pending, setPending] = useState<string | null>(null);

  return (
    <Card title={t('interface.approvalsTitle')} data-testid="settings-interfaces">
      <p className="text-sm text-text-secondary">{t('interface.approvalsBody')}</p>
      {interfaces.length === 0 ? (
        <p className="text-sm text-text-muted">{t('interface.none')}</p>
      ) : (
        <ul className="divide-y divide-hairline">
          {interfaces.map((iface) => (
            <li
              key={iface.name}
              className="flex items-center gap-default py-2"
              data-testid={`settings-interface-${iface.name}`}
            >
              <span className="figure font-medium text-text-primary">{iface.name}</span>
              <span className="text-sm text-text-muted">{iface.speed} Mbps</span>
              <span className="ml-auto flex items-center gap-default">
                {iface.approved ? (
                  <StatusPill tone="success" label={t('interface.approved')} />
                ) : (
                  <>
                    <StatusPill tone="warning" label={t('interface.notApproved')} />
                    <Button
                      size="sm"
                      onClick={() => setPending(iface.name)}
                      data-testid={`settings-interface-approve-${iface.name}`}
                    >
                      {t('interface.approveConfirm', { name: iface.name })}
                    </Button>
                  </>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
      <ApproveInterfaceDialog
        name={pending}
        onClose={() => setPending(null)}
        onApproved={() => {
          setPending(null);
          onRefresh();
        }}
      />
    </Card>
  );
}
