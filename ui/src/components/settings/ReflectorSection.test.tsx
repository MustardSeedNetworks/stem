import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ReflectorSection } from './ReflectorSection';
import type { ReflectorProfile } from './types';

afterEach(cleanup);

describe('ReflectorSection — profile choice', () => {
  it('checks the current profile and reports a new choice', () => {
    const onProfileChange = vi.fn<(profile: ReflectorProfile) => void>();
    render(<ReflectorSection profile="msn" onProfileChange={onProfileChange} />);

    expect(screen.getByRole('radio', { name: 'MSN' })).toBeChecked();
    fireEvent.click(screen.getByRole('radio', { name: 'Custom' }));
    expect(onProfileChange).toHaveBeenCalledWith('custom');
  });

  it('follows the profile it is given', () => {
    const { rerender } = render(<ReflectorSection profile="msn" onProfileChange={() => {}} />);
    rerender(<ReflectorSection profile="all" onProfileChange={() => {}} />);

    expect(screen.getByRole('radio', { name: 'All' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'MSN' })).not.toBeChecked();
  });
});
