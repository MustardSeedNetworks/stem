/**
 * reactCompilerActive.test.tsx — proves the React Compiler runs in the test
 * environment, not just in the production build.
 *
 * vite.config.ts and vitest.config.ts declare their plugins separately, so it
 * is entirely possible to ship compiled components while testing un-compiled
 * ones. That gap is invisible: every test still passes, it just stops testing
 * what ships — a memo the compiler subsumes looks required, and a compiler
 * regression could never fail a test.
 *
 * The probe writes no memo of its own. `onPick` closes over state that never
 * changes, so a compiled build holds its identity across re-renders and the
 * counter stays at zero; un-compiled, it is a fresh closure every render and
 * the counter climbs. The count is therefore a direct read on whether the
 * compiler is in the pipeline.
 *
 * The comparison happens inside an effect against a ref rather than through a
 * dependency array, because a dependency array is exactly what a static lint
 * rule objects to here — it can see that `onPick` has no memo, and it cannot
 * see the compiler that gives it one.
 *
 * The defaulted-prop case is the one the compiler can lose on its own:
 * babel-plugin-react-compiler 1.0.0 cannot lower `{ disabled = false }` under
 * @babel/core 8 and skips that whole component without failing the build
 * (#1608), while a component with plain props stays compiled.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { type ReactElement, useEffect, useRef, useState } from 'react';
import { describe, expect, it } from 'vitest';

function Probe({ onIdentityChange }: { onIdentityChange: () => void }): ReactElement {
  const [tick, setTick] = useState(0);
  const [items] = useState(['a', 'b']);

  const onPick = () => {
    void items;
  };

  const previous = useRef<(() => void) | null>(null);
  useEffect(() => {
    if (previous.current !== null && previous.current !== onPick) {
      onIdentityChange();
    }
    previous.current = onPick;
  });

  return (
    <button type="button" onClick={() => setTick((n) => n + 1)}>
      tick {tick}
    </button>
  );
}

function DefaultedPropProbe({
  label = 'tick',
  onIdentityChange,
}: {
  label?: string;
  onIdentityChange: () => void;
}): ReactElement {
  const [tick, setTick] = useState(0);
  const [items] = useState(['a', 'b']);

  const onPick = () => {
    void items;
  };

  const previous = useRef<(() => void) | null>(null);
  useEffect(() => {
    if (previous.current !== null && previous.current !== onPick) {
      onIdentityChange();
    }
    previous.current = onPick;
  });

  return (
    <button type="button" onClick={() => setTick((n) => n + 1)}>
      {label} {tick}
    </button>
  );
}

describe('React Compiler', () => {
  it('is active in the test environment, so tests exercise what ships', () => {
    let identityChanges = 0;
    render(
      <Probe
        onIdentityChange={() => {
          identityChanges += 1;
        }}
      />,
    );

    fireEvent.click(screen.getByRole('button'));
    fireEvent.click(screen.getByRole('button'));

    expect(
      identityChanges,
      'a callback with no hand-written memo churned identity across re-renders — the React ' +
        'Compiler is not running in vitest, so the suite exercises un-compiled components ' +
        'while the bundle ships compiled ones',
    ).toBe(0);
  });

  it('compiles a component with a defaulted prop', () => {
    let identityChanges = 0;
    render(
      <DefaultedPropProbe
        onIdentityChange={() => {
          identityChanges += 1;
        }}
      />,
    );

    fireEvent.click(screen.getByRole('button'));
    fireEvent.click(screen.getByRole('button'));

    expect(screen.getByRole('button').textContent).toBe('tick 2');
    expect(
      identityChanges,
      'the React Compiler skipped a component because one of its props has a default — ' +
        '@babel/core and babel-plugin-react-compiler no longer agree on the syntax tree',
    ).toBe(0);
  });
});
