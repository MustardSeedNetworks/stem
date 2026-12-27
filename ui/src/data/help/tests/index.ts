/**
 * @fileoverview Stem - Tests Index
 * @description Aggregates all test partials and provides search/lookup helpers.
 */

import { categories } from '../categories';
import type { TestHelp } from '../types';
import { customTests } from './custom';
import { mefTests } from './mef';
import { pathCheckTests } from './pathcheck';
import { probeTests } from './probe';
import { rfc2544Tests } from './rfc2544';
import { rfc2889Tests } from './rfc2889';
import { rfc6349Tests } from './rfc6349';
import { tsnTests } from './tsn';
import { twoWayTests } from './twoway';
import { y1564Tests } from './y1564';

export const tests: Record<string, TestHelp> = {
  ...rfc2544Tests,
  ...y1564Tests,
  ...rfc2889Tests,
  ...rfc6349Tests,
  ...pathCheckTests,
  ...twoWayTests,
  ...probeTests,
  ...mefTests,
  ...tsnTests,
  ...customTests,
};

// Helper function to get tests by category
export function getTestsByCategory(categoryId: string): TestHelp[] {
  const cat = categories[categoryId];
  if (!cat) {
    return [];
  }
  // filter(Boolean) drops the undefined values but does not narrow the type;
  // an explicit predicate does both.
  return cat.tests.map((id) => tests[id]).filter((test): test is TestHelp => test !== undefined);
}

// Helper to search tests
export function searchTests(keyword: string): TestHelp[] {
  const lower = keyword.toLowerCase();
  return Object.values(tests).filter(
    (t) =>
      t.name.toLowerCase().includes(lower) ||
      t.summary.toLowerCase().includes(lower) ||
      t.techDesc.toLowerCase().includes(lower) ||
      t.laymanDesc.toLowerCase().includes(lower),
  );
}
