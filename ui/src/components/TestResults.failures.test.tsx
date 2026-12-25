/**
 * TestResults.failures.test.tsx — why a run failed, in the page's language. The
 * daemon sends a code with its values; its English text is for those that have none.
 */
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import i18n from '../i18n';
import type { TestResult } from '../types/api';
import type { RunPlanStep } from '../types/generated/test-result';
import { TestResults } from './TestResults';

function show(step: Partial<RunPlanStep>, run: Partial<TestResult> = {}): void {
  render(
    <TestResults
      testStatus="error"
      runError={{ errorHint: 'English hint.' }}
      result={{
        testType: 'rfc2544_latency',
        module: 'benchmark',
        status: 'error',
        verdict: 'error',
        steps: [
          { testType: 'rfc2544_latency', module: 'benchmark', status: 'failed', ...step },
        ] as RunPlanStep[],
        ...run,
      }}
    />,
  );
}

describe('why a run failed', () => {
  afterEach(async () => {
    cleanup();
    await i18n.changeLanguage('en');
  });

  it('words a failure and its next step by its code', async () => {
    await i18n.changeLanguage('es');
    const failure = { code: 'no_return' };
    show(
      { error: 'The peer returned no frames.', failure },
      { error: 'The peer returned no frames.', failure },
    );

    const { message, hint } = i18n.getResourceBundle('es', 'failures').no_return;
    expect(screen.getByTestId('action-error')).toHaveTextContent(message);
    expect(screen.getByTestId('action-error-hint')).toHaveTextContent(hint);
    expect(screen.getByTestId('run-plan-result-0')).toHaveTextContent(message);
    expect(document.body).not.toHaveTextContent('returned no frames');
    expect(document.body).not.toHaveTextContent('English hint');
  });

  it('writes a number as the language does, without grouping it', async () => {
    await i18n.changeLanguage('es');
    show({
      status: 'inconclusive',
      failure: { code: 'link_fell', values: { from: 2500, to: 97.5 } },
    });

    expect(screen.getByTestId('run-plan-result-0')).toHaveTextContent(/2500.*97,5 Mbps/);
  });

  it.each([
    ['without a code', undefined],
    ['with a code this page does not know', { code: 'later_version' }],
  ])('keeps the text of a failure %s', async (_, failure) => {
    await i18n.changeLanguage('es');
    show({ error: 'The clock went backwards.', ...(failure ? { failure } : {}) });

    expect(screen.getByTestId('run-plan-result-0')).toHaveTextContent('The clock went backwards.');
  });

  it('shows a value from another device as text only', () => {
    const address = '<img src=x onerror=alert(1)>$t(common:app.title)';
    show({ error: 'English.', failure: { code: 'other_reflector', values: { address } } });

    expect(screen.getByTestId('run-plan-result-0')).toHaveTextContent(address);
    expect(document.querySelector('img')).toBeNull();
  });
});
