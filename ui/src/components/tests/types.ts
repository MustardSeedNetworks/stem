/**
 * Types shared by the per-standard test pickers on the module pages.
 */

/** One test in a picker: its daemon id and the copy beside its checkbox. */
export interface TestDefinition {
  id: string;
  name: string;
  desc: string;
  tooltip: string;
}

export interface TestSectionProps {
  selectedTests: string[];
  onToggleTest: (testId: string) => void;
}
