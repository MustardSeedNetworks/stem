import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { tests } from '../data/help/tests';
import { tutorials } from '../data/help/tutorials';
import { HelpDrawer } from './HelpDrawer';

vi.mock('@mustardseednetworks/ui-shared/useBuildVersion', () => ({
  useBuildVersion: () => ({
    version: 'v0.24.120',
    commit: 'test',
    buildTime: '2026-09-15',
    uiBuildHash: 'test',
  }),
}));

const writeText = vi.fn<(text: string) => Promise<void>>();

beforeEach(() => {
  writeText.mockReset().mockResolvedValue();
  Object.defineProperty(navigator, 'clipboard', {
    value: { writeText },
    configurable: true,
  });
});

afterEach(cleanup);

const tutorialList = Object.values(tutorials);
const quickstart = tutorials.quickstart;
if (!quickstart) throw new Error('the quickstart tutorial is the fixture these tests walk');

function openTutorials(): void {
  render(<HelpDrawer isOpen onClose={() => {}} />);
  fireEvent.click(screen.getByRole('tab', { name: 'Tutorials' }));
}

function search(query: string): void {
  fireEvent.change(screen.getByRole('searchbox'), { target: { value: query } });
}

describe('HelpDrawer tutorials', () => {
  it('lists every tutorial with its duration and level', () => {
    openTutorials();
    for (const tutorial of tutorialList) {
      const heading = screen.getByRole('heading', { name: tutorial.title });
      const card = heading.closest('.panel');
      expect(card).toHaveTextContent(tutorial.duration);
      expect(card).toHaveTextContent(tutorial.level);
    }
  });

  it('filters by title or description, ignoring case, and shows nothing for no match', () => {
    openTutorials();
    search(quickstart.title.toUpperCase());
    expect(screen.getByRole('button', { name: new RegExp(quickstart.title) })).toBeVisible();

    search(quickstart.description.slice(0, 20).toLowerCase());
    expect(screen.getByRole('button', { name: new RegExp(quickstart.title) })).toBeVisible();

    search('zz-no-tutorial-says-this');
    for (const tutorial of tutorialList) {
      expect(screen.queryByRole('button', { name: new RegExp(tutorial.title) })).toBeNull();
    }
  });

  it('walks a tutorial: numbered steps, command, expected output and tip, then back', () => {
    openTutorials();
    fireEvent.click(screen.getByRole('button', { name: new RegExp(quickstart.title) }));

    expect(screen.getByRole('heading', { name: quickstart.title, level: 3 })).toBeVisible();
    quickstart.steps.forEach((step, index) => {
      const heading = screen.getByRole('heading', {
        name: step.title,
        level: 4,
      });
      const card = heading.parentElement?.parentElement;
      if (!card) throw new Error(`step ${step.title} has no card`);
      expect(within(card).getByText(String(index + 1))).toBeVisible();
      if (step.command) expect(card).toHaveTextContent(`$ ${step.command}`);
      if (step.expected) expect(card).toHaveTextContent(`Expected: ${step.expected}`);
      if (step.tip) expect(card).toHaveTextContent(`Tip: ${step.tip}`);
    });

    fireEvent.click(screen.getByRole('button', { name: 'Back to Tutorials' }));
    expect(screen.queryByRole('button', { name: 'Back to Tutorials' })).toBeNull();
    expect(screen.queryByRole('heading', { name: quickstart.steps[0].title })).toBeNull();
    expect(screen.getByRole('button', { name: new RegExp(quickstart.title) })).toBeVisible();
  });

  function copyFirstCommand(): HTMLElement {
    openTutorials();
    fireEvent.click(screen.getByRole('button', { name: new RegExp(quickstart.title) }));
    const [first] = screen.getAllByRole('button', {
      name: 'Copy command to clipboard',
    });
    if (!first) throw new Error('the quickstart has a command to copy');
    fireEvent.click(first);
    return first;
  }

  it('copies a step command, and shows the tick for two seconds', async () => {
    vi.useFakeTimers();
    try {
      const button = copyFirstCommand();
      expect(writeText).toHaveBeenCalledWith(quickstart.steps.find((s) => s.command)?.command);
      await act(async () => undefined);
      await act(() => vi.advanceTimersByTimeAsync(1999));
      expect(button.querySelector('.text-status-success')).not.toBeNull();
      await act(() => vi.advanceTimersByTimeAsync(1));
      expect(button.querySelector('.text-status-success')).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it('claims nothing was copied when the clipboard refuses', async () => {
    writeText.mockRejectedValue(new DOMException('Write permission denied.'));
    const button = copyFirstCommand();
    await act(async () => undefined);
    expect(button.querySelector('.text-status-success')).toBeNull();
  });

  it('leaves no timer running once it is closed', async () => {
    const clear = vi.spyOn(globalThis, 'clearTimeout');
    const set = vi.spyOn(globalThis, 'setTimeout');
    copyFirstCommand();
    await act(async () => undefined);
    const at = set.mock.calls.findIndex(([, ms]) => ms === 2000);
    const timer = set.mock.results[at]?.value;
    expect(timer).toBeDefined();
    cleanup();
    expect(clear).toHaveBeenCalledWith(timer);
    vi.restoreAllMocks();
  });
});

describe('HelpDrawer tests tab', () => {
  it('narrows to matching tests with a count, opens one and returns to the list', () => {
    render(<HelpDrawer isOpen onClose={() => {}} />);
    search('latency');

    const list = screen.getByTestId('help-drawer-tests');
    const cards = within(list).getAllByRole('button');
    expect(list).toHaveTextContent(`Found ${cards.length} tests`);
    expect(cards.length).toBeLessThan(Object.keys(tests).length);

    const [card] = cards;
    if (!card) throw new Error('a latency search matches at least one test');
    fireEvent.click(card);
    expect(screen.getByTestId('help-back-to-tests')).toBeVisible();

    fireEvent.click(screen.getByTestId('help-back-to-tests'));
    expect(screen.getByTestId('help-drawer-tests')).toBeVisible();
  });
});
