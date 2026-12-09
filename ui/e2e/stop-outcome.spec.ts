import { expect } from '@playwright/test';
import { test } from './fixtures';
import { skipSetupWizard } from './helpers/auth';
import { useRole } from './helpers/role';

/**
 * Stop is a request with an outcome (#1080).
 *
 * `handleStopTest` used to ignore `response.ok` and log any failure as
 * "non-critical", so a stop the daemon refused looked exactly like a stop it
 * performed: the spinner ended and nothing was said. The daemon answers
 * `409 conflict` with "No test or reflector is running...", and that sentence
 * has to reach the operator.
 *
 * **The stop request is real.** What is frozen is the *precondition*: only
 * `GET /api/v1/stats` is intercepted, and only its `testStatus` field is
 * rewritten to `running` — the rest of the payload is the daemon's own,
 * fetched per request. That is needed because both Stop controls render only
 * while polled status says a run is in flight, so the stale-poll window this
 * row is about (the run ended, another tab stopped it) is otherwise
 * unreachable from a browser. `POST /api/v1/test/stop` is never intercepted:
 * the 400 asserted below is the daemon's, and an E2E that faked it would be
 * mocking the thing under test (memory `niac-p1b2-editor-rewire`).
 *
 * "Stop mid-run reaches stopped" lives in `reflector-run.spec.ts`, not here.
 * It needs a real run, and a real run is exclusive daemon state: one daemon
 * serves the whole suite, so a reflector started by one project makes THIS
 * test's stop succeed instead of being refused. That is not hypothetical —
 * it is what happened when the two shared a file. That spec is therefore
 * opt-in and single-project; see its own header.
 *
 * The transition itself is also pinned by unit tests over `resolveStopOutcome`
 * and `StopOutcomeMessage`.
 */

const STATS_ENDPOINT = '**/api/v1/stats';

/** Report a run in flight, leaving every other field the daemon's own. */
async function freezeStatusRunning(page: import('@playwright/test').Page): Promise<void> {
  await page.route(STATS_ENDPOINT, async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as Record<string, unknown>;
    await route.fulfill({ response, json: { ...body, testStatus: 'running' } });
  });
}

test.describe('stop outcome', () => {
  test.beforeEach(async ({ page }) => {
    await skipSetupWizard(page);
    await useRole(page, 'test_master');
  });

  test.afterEach(async ({ page }) => {
    await page.unrouteAll({ behavior: 'wait' });
  });

  test('a refused stop shows the daemon’s own sentence', async ({ page }) => {
    await freezeStatusRunning(page);

    await page.goto('/tests/benchmark');

    const stop = page.getByTestId('stop-test-button');
    await expect(stop).toBeVisible({ timeout: 10000 });
    await stop.click();

    const message = page.getByTestId('test-stop-message');
    await expect(message).toBeVisible({ timeout: 10000 });
    // The daemon's text, not a client paraphrase and not the envelope's error
    // *type* ("Bad Request"), which is what the shared classifier used to read.
    await expect(message).toContainText(
      'No test or reflector is running, so there is nothing to stop.',
    );
    await expect(message.getByTestId('action-error-hint')).toContainText('Refresh the page');
    await expect(message).not.toHaveText(/Bad Request/);

    // A refusal is announced, not merely displayed.
    await expect(message).toHaveAttribute('role', 'alert');

    // The control comes back: `stopping` is not a terminal state.
    await expect(stop).toBeEnabled();
  });
});
