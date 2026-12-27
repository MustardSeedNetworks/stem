import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiFailure } from '../lib/apiError';
import { readReflectorConfig, saveReflectorAutostart } from '../lib/reflectorAutostart';
import type { ReflectorConfig } from '../types/generated/reflector-config';
import { ReflectorAutostart } from './ReflectorAutostart';

vi.mock('../lib/reflectorAutostart', () => ({
  readReflectorConfig: vi.fn(),
  saveReflectorAutostart: vi.fn(),
}));

const { markRoleSaved } = vi.hoisted(() => ({ markRoleSaved: vi.fn() }));
vi.mock('../contexts/RoleContext', () => ({
  useRole: () => ({ role: 'test_master', markRoleSaved }),
}));

const config = (overrides: Partial<ReflectorConfig> = {}): ReflectorConfig => ({
  profile: 'all',
  signatureFilter: [],
  ouiFilter: '',
  portFilter: 0,
  ...overrides,
});

function renderCard(interfaceName = 'eth0', supported = true) {
  const onApproved = vi.fn();
  render(
    <ReflectorAutostart
      supported={supported}
      interfaceName={interfaceName}
      profile="netally"
      onApproved={onApproved}
    />,
  );
  return onApproved;
}

const toggle = () => screen.getByTestId('reflector-autostart-toggle');

beforeEach(() => {
  vi.mocked(readReflectorConfig).mockResolvedValue(config());
});

afterEach(() => {
  vi.clearAllMocks();
});

describe('ReflectorAutostart', () => {
  it('records the selected interface and profile, and says so', async () => {
    vi.mocked(saveReflectorAutostart).mockResolvedValue(
      config({ autostart: true, interface: 'eth0', profile: 'netally' }),
    );
    renderCard();
    await waitFor(() => expect(toggle()).toBeEnabled());

    await userEvent.click(toggle());

    expect(saveReflectorAutostart).toHaveBeenCalledWith({
      enabled: true,
      interface: 'eth0',
      profile: 'netally',
    });
    await waitFor(() => expect(toggle()).toBeChecked());
    expect(toggle()).toHaveAccessibleDescription(/on eth0/);
    expect(markRoleSaved).toHaveBeenCalledWith('reflector');
  });

  it('shows what is recorded, and turns it off without an interface selected', async () => {
    vi.mocked(readReflectorConfig).mockResolvedValue(
      config({ autostart: true, interface: 'eth3' }),
    );
    vi.mocked(saveReflectorAutostart).mockResolvedValue(config({ interface: 'eth3' }));
    renderCard('');
    await waitFor(() => expect(toggle()).toBeChecked());
    expect(toggle()).toHaveAccessibleDescription(/on eth3/);
    expect(screen.queryByTestId('reflector-autostart-update')).toBeNull();

    await userEvent.click(toggle());

    expect(saveReflectorAutostart).toHaveBeenCalledWith({ enabled: false });
    await waitFor(() => expect(toggle()).not.toBeChecked());
    expect(markRoleSaved).toHaveBeenCalledWith('test_master');
  });

  it('offers the current selection when something else is recorded', async () => {
    vi.mocked(readReflectorConfig).mockResolvedValue(
      config({ autostart: true, interface: 'eth3', profile: 'netally' }),
    );
    vi.mocked(saveReflectorAutostart).mockResolvedValue(
      config({ autostart: true, interface: 'eth0', profile: 'netally' }),
    );
    renderCard();

    await userEvent.click(await screen.findByTestId('reflector-autostart-update'));

    await waitFor(() => expect(screen.queryByTestId('reflector-autostart-update')).toBeNull());
    expect(toggle()).toHaveAccessibleDescription(/on eth0/);
  });

  it('stays off and offers the approval when the interface is not approved', async () => {
    vi.mocked(saveReflectorAutostart).mockRejectedValue(
      new ApiFailure({ code: 'interface_not_approved', message: 'eth0 needs approval.' }),
    );
    renderCard();
    await waitFor(() => expect(toggle()).toBeEnabled());

    await userEvent.click(toggle());

    expect(await screen.findByTestId('start-error-approve')).toBeInTheDocument();
    expect(markRoleSaved).not.toHaveBeenCalled();
    expect(toggle()).not.toBeChecked();
  });

  it('is absent where there is no reflector to start', () => {
    renderCard('eth0', false);

    expect(screen.queryByTestId('reflector-autostart')).toBeNull();
    expect(readReflectorConfig).not.toHaveBeenCalled();
  });
});
