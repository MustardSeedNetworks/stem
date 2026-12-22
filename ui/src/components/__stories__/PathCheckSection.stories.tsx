import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { defaultPathCheckConfig, type PathCheckConfig } from '../PathCheckConfigForm';
import { PathCheckSection } from '../tests/PathCheckSection';
import { selectedPathCheckTests } from './storyData';

const meta: Meta<typeof PathCheckSection> = {
  title: 'Tests/PathCheckSection',
  component: PathCheckSection,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof PathCheckSection>;

export const Default: Story = {
  render: () => {
    const [selectedTests, setSelectedTests] = useState<string[]>(selectedPathCheckTests);
    const [config, setConfig] = useState<PathCheckConfig>(defaultPathCheckConfig);

    return (
      <PathCheckSection
        selectedTests={selectedTests}
        onToggleTest={(testId) =>
          setSelectedTests((prev) =>
            prev.includes(testId) ? prev.filter((t) => t !== testId) : [...prev, testId],
          )
        }
        config={config}
        onConfigChange={setConfig}
      />
    );
  },
};
