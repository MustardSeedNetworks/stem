/**
 * Which selected test ids belong to which config form.
 *
 * Each ConfigForm used to carry its own prefix test inline, so a page had no
 * way to ask "is anything of mine selected?" without repeating the form's
 * private rule. The rule lives here once: the forms read it, and a module
 * page's Run reads it to start only the tests that page owns.
 */

export type TestGroup =
  | 'rfc2544'
  | 'y1564'
  | 'trafficgen'
  | 'probe'
  | 'rfc2889'
  | 'pathCheck'
  | 'rfc6349'
  | 'twoWay'
  | 'tsn';

const belongsTo: Record<TestGroup, (id: string) => boolean> = {
  rfc2544: (id) => id.startsWith('rfc2544'),
  y1564: (id) => id.startsWith('y1564') || id.startsWith('mef'),
  trafficgen: (id) => id.startsWith('trafficgen_') || id === 'custom_stream',
  probe: (id) => id === 'udp_probe',
  rfc2889: (id) => id.startsWith('rfc2889'),
  pathCheck: (id) => id.startsWith('pathcheck_'),
  rfc6349: (id) => id.startsWith('rfc6349_'),
  twoWay: (id) => id === 'two_way_throughput',
  tsn: (id) => id.startsWith('tsn_'),
};

export function hasGroupTests(group: TestGroup, selectedTests: readonly string[]): boolean {
  return selectedTests.some(belongsTo[group]);
}

/**
 * The selected tests a module page runs: the ones in its own groups, in
 * selection order. The selection is one list across every page, so Run on one
 * page must not also start what is ticked on another.
 */
export function testsInGroups(
  groups: readonly TestGroup[],
  selectedTests: readonly string[],
): string[] {
  return selectedTests.filter((id) => groups.some((group) => belongsTo[group](id)));
}
