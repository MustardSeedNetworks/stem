import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { enterLinkSpeed } from '../lib/linkLimits';
import type { InterfaceInfo } from '../types/api';
import { LinkSpeedField } from './LinkSpeedField';

vi.mock('../lib/linkLimits', async (original) => ({
  ...(await original<typeof import('../lib/linkLimits')>()),
  enterLinkSpeed: vi.fn(),
}));

const iface = (linkSpeed?: InterfaceInfo['linkSpeed']): InterfaceInfo =>
  ({ name: 'eth0', approved: true, ...(linkSpeed ? { linkSpeed } : {}) }) as InterfaceInfo;

describe('LinkSpeedField', () => {
  beforeEach(() => {
    vi.mocked(enterLinkSpeed).mockReset().mockResolvedValue({ mbps: 1000, source: 'entered' });
  });

  it('asks for a speed that the driver does not report', async () => {
    const onChanged = vi.fn();
    render(<LinkSpeedField iface={iface()} onChanged={onChanged} />);
    const save = screen.getByRole('button', { name: 'Save' });
    expect(save).toBeDisabled();
    await userEvent.type(screen.getByTestId('link-speed-input'), '1000');
    await userEvent.click(save);
    expect(enterLinkSpeed).toHaveBeenCalledWith('eth0', 1000);
    await waitFor(() => expect(onChanged).toHaveBeenCalled());
  });

  it('says where the speed comes from, and lets an entry be cleared', async () => {
    const { rerender } = render(
      <LinkSpeedField iface={iface({ mbps: 10000, source: 'reported' })} onChanged={vi.fn()} />,
    );
    expect(screen.getByTestId('link-speed')).toHaveTextContent(
      '10000 Mbps, reported by the driver',
    );
    expect(screen.queryByRole('button', { name: /driver/ })).toBeNull();

    rerender(
      <LinkSpeedField iface={iface({ mbps: 1000, source: 'entered' })} onChanged={vi.fn()} />,
    );
    expect(screen.getByTestId('link-speed')).toHaveTextContent(
      '1000 Mbps, entered by the operator',
    );
    await userEvent.click(screen.getByRole('button', { name: /driver/ }));
    expect(enterLinkSpeed).toHaveBeenCalledWith('eth0', 0);
  });

  it('keeps the note on a virtual card apart from the speed', () => {
    render(
      <LinkSpeedField iface={iface({ mbps: 10000, source: 'virtual' })} onChanged={vi.fn()} />,
    );
    expect(screen.getByText('Link speed: 10000 Mbps, reported by a virtual card')).toBeVisible();
    expect(screen.getByText(/^A virtual card reports a speed of its own making\./)).toBeVisible();
  });

  it('shows why an entry was refused, and lets the change be given up', async () => {
    vi.mocked(enterLinkSpeed).mockRejectedValue(new Error('refused'));
    render(
      <LinkSpeedField iface={iface({ mbps: 1000, source: 'reported' })} onChanged={vi.fn()} />,
    );
    await userEvent.click(screen.getByRole('button', { name: 'Change' }));
    await userEvent.type(screen.getByTestId('link-speed-input'), '2000{Enter}');
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.getByTestId('link-speed')).toBeInTheDocument();
  });
});
