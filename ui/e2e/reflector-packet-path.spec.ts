import { skipSetupWizard } from '@mustardseednetworks/ui-shared/e2e/auth';
import { expect, type Page } from '@playwright/test';
import { test } from './fixtures';
import { STUB_INTERFACE, stubInterfaces } from './helpers/daemon';
import { rail } from './helpers/rail';
import { useRole } from './helpers/role';
import { openSettingsTab } from './helpers/settings';

/**
 * The Reflector page names the packet path a running reflector reached and,
 * when it fell back from XDP, why (ADR-0014 §4).
 *
 * CI's daemon is CGO-less and has no reflector dataplane, so a real run
 * cannot reach either path there. What is stubbed is the daemon's report:
 * `/api/v1/stats` keeps the daemon's own fields and gains `testStatus:
 * running` with one `reflectorPacketPath` per case. Every reason the daemon
 * can send has a case, so a reason the page cannot render fails here.
 */

type Reason =
  | 'unprivileged_container'
  | 'missing_capability'
  | 'kernel_too_old'
  | 'driver_rejected'
  | 'setup_failed'
  | 'interface_busy'
  | 'memlock_limit'
  | 'not_built';

const reasons: Record<Reason, string> = {
  unprivileged_container: 'unprivileged container',
  missing_capability: 'missing CAP_BPF',
  kernel_too_old: 'older than 5.9',
  driver_rejected: 'driver refused XDP',
  setup_failed: 'could not be set up',
  interface_busy: 'already uses XDP',
  memlock_limit: 'memory-lock limit',
  not_built: 'no XDP packet path',
};

async function reportPacketPath(page: Page, packetPath: Record<string, unknown>): Promise<void> {
  await page.route('**/api/v1/stats', async (route) => {
    const response = await page.request.get(route.request().url());
    const body = (await response.json()) as Record<string, unknown>;
    await route.fulfill({
      response,
      json: { ...body, testStatus: 'running', reflectorPacketPath: packetPath },
    });
  });
}

async function openReflector(page: Page): Promise<void> {
  await page.goto('/reflector');
  const select = page.getByTestId('header-interface-select');
  await expect(select).toBeVisible({ timeout: 10000 });
  await select.selectOption(STUB_INTERFACE.name);
}

test.describe('reflector packet path', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await useRole(page, 'reflector');
    await stubInterfaces(page);
  });

  test('names XDP with its attach and bind mode', async ({ page }) => {
    await reportPacketPath(page, {
      path: 'xdp',
      xdpAttach: 'native',
      zeroCopy: true,
      inKernelReflect: false,
      queues: 4,
      realtime: true,
      fallbackReason: null,
      detail: 'XDP, native attach, zero-copy, 4 receive queues.',
    });
    await openReflector(page);

    await expect(page.getByTestId('packet-path')).toContainText('XDP (native, zero-copy)');
    await expect(page.getByTestId('packet-path-reason')).toHaveCount(0);
  });

  test('says when the kernel answers the frames itself', async ({ page }) => {
    await reportPacketPath(page, {
      path: 'xdp',
      xdpAttach: 'native',
      zeroCopy: false,
      inKernelReflect: true,
      queues: 4,
      realtime: true,
      fallbackReason: null,
      detail: 'XDP, native attach, answered in the kernel, 4 receive queues.',
    });
    await openReflector(page);

    await expect(page.getByTestId('packet-path')).toContainText(
      'XDP (native, answered in the kernel)',
    );
    await expect(page.getByTestId('packet-path-normal-priority')).toHaveCount(0);
  });

  test('shows the path under the reflector’s interface in Settings', async ({ page }) => {
    await reportPacketPath(page, {
      path: 'af_packet',
      xdpAttach: null,
      zeroCopy: false,
      inKernelReflect: false,
      queues: 1,
      realtime: true,
      fallbackReason: 'unprivileged_container',
      detail: '',
    });
    await openReflector(page);
    await rail(page, 'rail-settings').click();
    await openSettingsTab(page, 'Daemon');

    const row = page.getByTestId(`settings-interface-${STUB_INTERFACE.name}`);
    await expect(row.getByTestId('packet-path')).toContainText('AF_PACKET');
    await expect(row.getByTestId('packet-path-reason')).toHaveAttribute(
      'data-reason',
      'unprivileged_container',
    );
  });

  for (const [reason, text] of Object.entries(reasons) as [Reason, string][]) {
    test(`explains the ${reason} fallback`, async ({ page }) => {
      await reportPacketPath(page, {
        path: reason === 'not_built' ? 'none' : 'af_packet',
        xdpAttach: null,
        zeroCopy: false,
        inKernelReflect: false,
        queues: 1,
        realtime: false,
        fallbackReason: reason,
        detail: '',
      });
      await openReflector(page);

      const line = page.getByTestId('packet-path-reason');
      await expect(line).toHaveAttribute('data-reason', reason);
      await expect(line).toContainText(text);
    });
  }
});
