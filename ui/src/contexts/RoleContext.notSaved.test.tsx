/** The daemon took the role but could not save it: kept in mind until it is saved. */

import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useAuthStore } from '../stores/auth-store';
import { ROLE_ENDPOINT, RoleProvider, useRole } from './RoleContext';

afterEach(() => {
  vi.restoreAllMocks();
  useAuthStore.setState({ isAuthenticated: false });
});

it('keeps in mind that the daemon could not save the role', async () => {
  window.localStorage.clear();
  useAuthStore.setState({ isAuthenticated: true });
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (url, init) => {
    if (url !== ROLE_ENDPOINT) return Response.json({ token: 'test-csrf-token' });
    if (init?.method !== 'POST') return Response.json({ mode: 'reflector' });
    return Response.json({
      status: 'updated',
      mode: 'test_master',
      previous: 'reflector',
      notSaved: true,
    });
  });
  const { result } = renderHook(() => useRole(), { wrapper: RoleProvider });
  expect(result.current.roleNotSaved).toBe(false);

  act(() => result.current.setRole('test_master'));

  await waitFor(() => expect(result.current.roleNotSaved).toBe(true));
  expect(result.current.role).toBe('test_master');

  act(() => result.current.markRoleSaved('reflector'));
  expect(result.current.roleNotSaved).toBe(true);

  act(() => result.current.markRoleSaved('test_master'));
  expect(result.current.roleNotSaved).toBe(false);
});
