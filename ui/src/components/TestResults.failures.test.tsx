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

  it('words a judgement by its code, with the frame size it is about', async () => {
    await i18n.changeLanguage('es');
    const values = { sent: 93.456, target: 100 };
    show({
      status: 'inconclusive',
      result: {
        verdict: 'inconclusive',
        message: 'English.',
        why: { code: 'service_below_target', values, frameSize: 1518 },
      } as RunPlanStep['result'],
    });

    const step = screen.getByTestId('run-plan-result-0');
    expect(step).toHaveTextContent(/1518.*93,46 Mbps.*100 Mbps/);
    expect(step).not.toHaveTextContent('English.');
  });

  it.each([
    ['a failure with a code', { failure: { code: 'no_return' } }, 'El par no devolvió'],
    ['a cause of the operating system', { hint: 'Check the routes.' }, 'No route.'],
  ])('shows %s before a judgement', async (_, cause, shown) => {
    await i18n.changeLanguage('es');
    const result = { verdict: 'error', why: { code: 'criteria_not_met' } };
    show({ error: 'No route.', ...cause, result: result as RunPlanStep['result'] });

    const step = screen.getByTestId('run-plan-result-0');
    expect(step).toHaveTextContent(shown);
    expect(step).not.toHaveTextContent(i18n.getResourceBundle('es', 'reasons').criteria_not_met);
  });

  it('says why a run was ended early', async () => {
    await i18n.changeLanguage('es');
    show({}, { status: 'cancelled', error: 'English.', why: { code: 'run_token_expired' } });

    expect(screen.getByTestId('action-error')).toHaveTextContent(
      i18n.getResourceBundle('es', 'reasons').run_token_expired,
    );
  });

  it('keeps the text of a judgement this page does not know', () => {
    const result = { verdict: 'fail', message: 'Later.', why: { code: 'later' } };
    show({ result: result as RunPlanStep['result'] });

    expect(screen.getByTestId('run-plan-result-0')).toHaveTextContent('Later.');
  });

  it('shows a value from another device as text only', () => {
    const address = '<img src=x onerror=alert(1)>$t(common:app.title)';
    show({ error: 'English.', failure: { code: 'other_reflector', values: { address } } });

    expect(screen.getByTestId('run-plan-result-0')).toHaveTextContent(address);
    expect(document.querySelector('img')).toBeNull();
  });
});
