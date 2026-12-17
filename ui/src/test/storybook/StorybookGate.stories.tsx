import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { expect, fn, userEvent, within } from 'storybook/test';

/**
 * The gate's own gate.
 *
 * A story harness that has never been shown to fail is not worth trusting —
 * that is the lesson from every other check in this repo that reported and
 * passed. These two stories are rendered normally in CI and pass; the contract
 * script re-runs them with VITE_STORYBOOK_INJECT_DEFECT set and requires the
 * suite to go red, once for a broken interaction and once for an
 * accessibility violation.
 */
type Defect = 'accessibility' | 'interaction';

interface SharedControlsProps {
  defect?: Defect;
  onSave: () => void;
}

function SharedControls({ defect, onSave }: SharedControlsProps) {
  // aria-hidden on the only label leaves the button with no discernible text.
  const buttonLabel = <span aria-hidden={defect === 'accessibility'}>Save target</span>;

  return (
    <form className="stack-md" onSubmit={(event) => event.preventDefault()}>
      <FormField label="Target address">
        {(control) => <Input {...control} defaultValue="192.0.2.1" />}
      </FormField>
      {/* Disabled swallows the click the play function asserts on. */}
      <Button disabled={defect === 'interaction'} onClick={onSave}>
        {buttonLabel}
      </Button>
    </form>
  );
}

const injectedDefect = import.meta.env.VITE_STORYBOOK_INJECT_DEFECT as Defect | undefined;

// No local `a11y: { test: 'error' }` override. It used to carry one, which
// meant this self-test passed on its own terms while every other story in the
// repository ran under the report-only global (#931) — a guard that proves the
// machinery works but not that it is switched on. Depending on the global
// setting instead makes turning the gate back down fail this script.
const meta = {
  title: 'Test/Storybook gate',
  component: SharedControls,
} satisfies Meta<typeof SharedControls>;

export default meta;
type Story = StoryObj<typeof meta>;

export const SharedComponentInteraction: Story = {
  args: {
    defect: injectedDefect === 'interaction' ? injectedDefect : undefined,
    onSave: fn(),
  },
  play: async ({ args, canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole('button', { name: 'Save target' }));
    await expect(args.onSave).toHaveBeenCalledOnce();
  },
};

export const SharedComponentAccessibility: Story = {
  args: {
    defect: injectedDefect === 'accessibility' ? injectedDefect : undefined,
    onSave: fn(),
  },
};
