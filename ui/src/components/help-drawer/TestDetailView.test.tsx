import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { tests } from '../../data/help/tests';
import { TestDetailView } from './TestDetailView';

afterEach(cleanup);

const all = Object.values(tests);

function renderDetail(id: string, simpleMode: boolean, copiedCommand: string | null = null) {
  const test = tests[id];
  if (!test) throw new Error(`no help entry for ${id}`);
  const props = {
    onBack: vi.fn<() => void>(),
    onCopy: vi.fn<(cmd: string) => void>(),
    onSelectTest: vi.fn<(t: typeof test) => void>(),
  };
  const view = render(
    <TestDetailView test={test} simpleMode={simpleMode} copiedCommand={copiedCommand} {...props} />,
  );
  return { test, props, ...view };
}

describe('TestDetailView', () => {
  it.each(all.map((t) => t.id))('%s renders every section its help entry carries', (id) => {
    const { test, container } = renderDetail(id, false);
    const text = container.textContent ?? '';

    expect(screen.getByRole('heading', { name: test.name, level: 3 })).toBeVisible();
    expect(text).toContain(test.standard);
    for (const param of test.parameters) expect(text).toContain(param.setting);
    expect(screen.queryAllByText('required')).toHaveLength(
      test.parameters.filter((p) => p.required).length,
    );
    for (const metric of test.metrics) expect(text).toContain(metric.name);
    for (const example of test.examples) expect(text).toContain(`$ ${example.command}`);
    expect(screen.queryAllByRole('button', { name: 'Copy command to clipboard' })).toHaveLength(
      test.examples.length,
    );
    for (const tip of test.tips) expect(text).toContain(tip);
    if (test.whenNotToUse) expect(text).toContain(test.whenNotToUse);

    const related = test.seeAlso.filter((ref) => tests[ref]);
    for (const ref of related) {
      expect(screen.getByRole('button', { name: tests[ref]?.name })).toBeVisible();
    }
    expect(
      screen.queryAllByTestId('help-standard-link').map((a) => a.getAttribute('href')),
    ).toEqual(test.seeAlso.filter((ref) => !tests[ref]));
  });

  it('switches the description and parameter text between simple and technical', () => {
    const technical = renderDetail('rfc2544_throughput', false);
    expect(screen.getByText('Technical Description')).toBeVisible();
    expect(technical.container).toHaveTextContent(technical.test.techDesc.slice(0, 40));
    technical.unmount();

    const simple = renderDetail('rfc2544_throughput', true);
    expect(screen.getByText('What This Test Does')).toBeVisible();
    expect(simple.container).toHaveTextContent(simple.test.laymanDesc.slice(0, 40));
    const [param] = simple.test.parameters;
    if (param) expect(simple.container).toHaveTextContent(param.laymanDesc.slice(0, 40));
  });

  it('names the methodology link on the custom stream and the standard elsewhere', () => {
    renderDetail('custom_stream', false);
    expect(screen.getByTestId('help-standard-link')).toHaveTextContent(
      'Related methodology: RFC 2544',
    );
    cleanup();
    const { test } = renderDetail('rfc2544_throughput', false);
    expect(screen.getByTestId('help-standard-link')).toHaveTextContent(
      `Standard reference: ${test.standard}`,
    );
  });

  it('wires back, copy and related-test selection to its callbacks', () => {
    const { test, props } = renderDetail('rfc2544_throughput', false);
    fireEvent.click(screen.getByTestId('help-back-to-tests'));
    expect(props.onBack).toHaveBeenCalledOnce();

    const [copy] = screen.getAllByRole('button', {
      name: 'Copy command to clipboard',
    });
    if (!copy) throw new Error('rfc2544_throughput has examples');
    fireEvent.click(copy);
    expect(props.onCopy).toHaveBeenCalledWith(test.examples[0]?.command);

    const relatedId = test.seeAlso.find((ref) => tests[ref]);
    const relatedTest = relatedId ? tests[relatedId] : undefined;
    if (!relatedTest) throw new Error('rfc2544_throughput links a related test');
    fireEvent.click(screen.getByRole('button', { name: relatedTest.name }));
    expect(props.onSelectTest).toHaveBeenCalledWith(relatedTest);
  });

  it('marks the command that was just copied', () => {
    const command = tests.rfc2544_throughput?.examples[0]?.command ?? null;
    const { container } = renderDetail('rfc2544_throughput', false, command);
    expect(container.querySelectorAll('svg.lucide-check')).toHaveLength(1);
  });
});
