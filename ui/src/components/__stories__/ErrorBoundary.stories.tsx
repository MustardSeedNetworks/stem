import type { Meta, StoryObj } from '@storybook/react-vite';
import type { ReactElement } from 'react';
import { ErrorBoundary } from '../ErrorBoundary';

const meta: Meta<typeof ErrorBoundary> = {
  title: 'Components/ErrorBoundary',
  component: ErrorBoundary,
  parameters: {
    layout: 'fullscreen',
    docs: {
      description: {
        component:
          'The app-level boundary: a render error below it shows a fallback with Reload instead of a blank page.',
      },
    },
  },
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof ErrorBoundary>;

function BuggyComponent(): never {
  throw new Error('Test error: Something went wrong in the component!');
}

function WorkingComponent(): ReactElement {
  return (
    <div className="p-8 text-center">
      <h2 className="text-xl font-semibold text-text-primary mb-2">Everything is working!</h2>
      <p className="text-text-secondary">This component rendered successfully.</p>
    </div>
  );
}

export const Default: Story = {
  args: {
    children: <WorkingComponent />,
  },
};

export const WithError: Story = {
  args: {
    children: <BuggyComponent />,
  },
  parameters: {
    docs: {
      description: {
        story: 'Shows the fallback when an error is caught.',
      },
    },
  },
};
