/** Campaigns that the daemon keeps but cannot read are counted, not hidden. */

import { screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { expect, it, vi } from 'vitest';
import { AppContext, type AppContextValue } from '../contexts/AppContext';
import { initialStats } from '../types/api';
import { CampaignsPage } from './CampaignsPage';
import { eth0 } from './campaignFixtures';
import { renderWithQueries } from './runHistoryHarness';

vi.mock('../contexts/LicenseContext', () => ({
  useLicense: () => ({ hasFeature: () => true, loading: false, status: { features: [] } }),
}));

vi.mock('../contexts/RoleContext', () => ({ useRole: () => ({ role: 'test_master' }) }));

vi.mock('../stores/auth-store', async (original) => ({
  ...(await original<object>()),
  authFetch: async (path: string): Promise<Response> =>
    Response.json(
      path === '/api/v1/devices'
        ? { devices: [], limit: 100 }
        : {
            campaigns: [],
            limit: 100,
            leftOut: { count: 2, folder: '/var/lib/stem/campaigns' },
          },
    ),
}));

it('says how many it cannot show and where, and never that there are none', async () => {
  const context = {
    interfaces: eth0(1000),
    selectedInterface: 'eth0',
    setSelectedInterface: vi.fn(),
    stats: initialStats,
    onRefresh: vi.fn(),
    selectedTests: [],
  } as unknown as AppContextValue;
  renderWithQueries(
    <MemoryRouter>
      <AppContext.Provider value={context}>
        <CampaignsPage />
      </AppContext.Provider>
    </MemoryRouter>,
  );
  expect(await screen.findByTestId('campaigns-left-out')).toHaveTextContent(
    /^2 campaigns are not shown: another version of Stem .* \/var\/lib\/stem\/campaigns\.$/,
  );
  expect(screen.queryByTestId('campaigns-table')).toBeNull();
});
