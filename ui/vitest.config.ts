/**
 * Vitest Configuration
 *
 * Purpose: Configures the Vitest test framework and test environment for Stem's frontend.
 * Handles test discovery, environment setup, and coverage reporting.
 *
 * Configuration:
 * - Globals: Enable global test functions (describe, it, expect) without imports
 * - Environment: jsdom - Simulates browser DOM for React component testing
 * - Setup files: Loads test/setup.ts for global mocks and utilities
 * - File discovery: Matches *.test.ts and *.spec.tsx patterns (recursive)
 * - Coverage: V8 provider with multiple report formats (text, json, html, lcov)
 *
 * Usage:
 * ```bash
 * npm test              # Run all tests
 * npm run test:watch   # Run with file watching
 * npm run test:coverage  # Generate coverage reports
 * npm test -- src/App.test.tsx  # Run specific test file
 * ```
 */

import { fileURLToPath, URL } from 'node:url';
import babel from '@rolldown/plugin-babel';
import react, { reactCompilerPreset } from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

// Node's own experimental webstorage global is read once per test file while
// the jsdom environment is set up, and each read prints
// "localStorage is not available because --localstorage-file was not provided".
// Nothing here uses it -- `localStorage` in a test resolves to jsdom's
// MemoryStorage on a proper http://localhost origin -- so the feature is turned
// off rather than the message silenced. Workers do not inherit the parent's
// CLI flags and worker_threads ignores execArgv for process-level options, so
// NODE_OPTIONS is the only channel that reaches them; setting it here rather
// than in the npm script keeps it working on Windows shells too.
process.env.NODE_OPTIONS = [process.env.NODE_OPTIONS, '--no-experimental-webstorage']
  .filter(Boolean)
  .join(' ');

const CLASS_NAMES = 'src/test/classNames.test.ts';

export default defineConfig({
  plugins: [
    react(),
    // The React Compiler, matching vite.config.ts. Without it the suite
    // exercises un-compiled components while the shipped bundle is compiled —
    // so a memo the compiler subsumes looks required here and a compiler
    // regression could never fail a test.
    babel({ presets: [reactCompilerPreset()] }),
  ],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
      '@locales': fileURLToPath(new URL('../internal/i18n/locales', import.meta.url)),
    },
    // Force module deduplication for i18next + react-i18next. Vitest's
    // jsdom environment otherwise creates separate i18next instances
    // when one is imported directly (`import i18next from 'i18next'`)
    // vs through react-i18next's chain. That breaks the i18n hook
    // tests because changeLanguage on the global instance doesn't
    // propagate to the React-context-scoped instance.
    dedupe: ['i18next', 'react-i18next', 'react', 'react-dom'],
  },
  test: {
    globals: true,
    environment: 'jsdom',
    // One jsdom per worker instead of one per file; each file still gets a
    // context of its own.
    pool: 'vmThreads',
    sequence: { hooks: 'list' },
    onConsoleLog(log, type) {
      if (type === 'stderr') {
        throw new Error(`Unexpected test warning: ${log}`);
      }
    },
    // Above what one findBy may take (src/test/setup.ts), so that a failure
    // names the element and not the clock.
    testTimeout: 30_000,
    projects: [
      {
        extends: true,
        test: {
          name: 'app',
          setupFiles: ['./src/test/setup.ts'],
          include: ['src/**/*.{test,spec}.{ts,tsx}'],
          exclude: [CLASS_NAMES, 'src/components/__stories__/**', 'node_modules/'],
        },
      },
      {
        // Reads the CSS the build makes. Tailwind loads only outside the app's
        // browser environment.
        extends: true,
        test: {
          name: 'class-names',
          environment: 'node',
          pool: 'threads',
          include: [CLASS_NAMES],
        },
      },
    ],
    coverage: {
      provider: 'v8',
      reporter: ['text', 'json', 'json-summary', 'html', 'lcov'],
      // Locale JSON is data, not code. v8 counts each imported .json file as
      // fully covered lines, so the 22 locale namespaces were adding 192
      // always-covered 'lines' and inflating the ratchet by ~0.9 points
      // without a single test asserting anything about them.
      exclude: ['node_modules/', 'src/test/', '**/*.d.ts', '**/*.config.*', 'dist/', '**/*.json'],
      // The enforced gate is scripts/check-ui-coverage.sh, which ratchets
      // against scripts/ui-coverage-baseline.txt (#824). The targets that
      // used to sit here are not gone — they are the target column of that
      // file, next to the floor CI actually enforces. Thresholds here would
      // fail the run before the ratchet could report anything useful.
    },
  },
});
