/**
 * Test Setup and Utilities
 *
 * Purpose: Shared test configuration for Vitest: the real i18n, the fleet's
 * browser stubs and missing-key gate (ui-shared), and a fetch mock.
 *
 * Dependencies: vitest, @testing-library/jest-dom
 * Applied In: All test files via vitest configuration
 */

import '@testing-library/jest-dom';
import {
  installBrowserStubs,
  installMemoryStorage,
} from '@mustardseednetworks/ui-shared/test/browserStubs';
import { installMissingKeyGate } from '@mustardseednetworks/ui-shared/test/i18nMissingKeyGate';
import { installProcessGuard } from '@mustardseednetworks/ui-shared/test/processGuard';
import { configure } from '@testing-library/react';
import i18next from 'i18next';
import { afterEach, beforeEach, vi } from 'vitest';

// ============================================================
// Real i18n
// ============================================================
// Initialising the real i18next (rather than mocking react-i18next with a
// fixed table) means a test that asserts on user-visible text is asserting
// on the actual locale files. The mock this replaces returned the key
// itself for anything not in its ~30-entry table and ignored t()'s options
// argument entirely, so defaultValue and interpolation silently vanished.
import '../i18n';

// ============================================================
// Waiting
// ============================================================
// How long findBy and waitFor keep looking. The default second covers a render,
// not a page whose module is compiled on demand while other work has the
// machine; a wait still ends as soon as it is met.
configure({ asyncUtilTimeout: 10_000 });

// ============================================================
// Browser APIs jsdom lacks, and the missing-key gate
// ============================================================
// The fleet's stubs (matchMedia, observers, EventSource, scrollIntoView,
// canvas) and an in-memory localStorage. They are plain classes, so the
// restoreAllMocks below leaves them installed.
installBrowserStubs();
const memoryStorage = installMemoryStorage();

// A key that does not resolve renders raw in the UI, so the test that
// provoked it fails rather than shipping it.
installMissingKeyGate(i18next);

// Files share a worker, so one that changes Node's process fails.
installProcessGuard();

// ============================================================
// fetch
// ============================================================
// No test reaches the network: an unstubbed request resolves undefined, and
// a suite that needs an answer mocks one.
const mockFetch = vi.fn();
global.fetch = mockFetch;

beforeEach(() => {
  vi.clearAllMocks();
  memoryStorage.clear();
  mockFetch.mockReset();
});

afterEach(() => {
  vi.restoreAllMocks();
});
