import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { defaultProbeConfig, type ProbeConfig } from '../ProbeConfigForm';
import { ProbeSection } from '../tests/ProbeSection';
import { selectedProbeTests } from './storyData';

const meta: Meta<typeof ProbeSection> = {
  title: 'Tests/ProbeSection',
  component: ProbeSection,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof ProbeSection>;

export const Default: Story = {
  render: () => {
    const [selectedTests, setSelectedTests] = useState<string[]>(selectedProbeTests);
    const [config, setConfig] = useState<ProbeConfig>(defaultProbeConfig);

    return (
      <div className="p-10">
        <ProbeSection
          selectedTests={selectedTests}
          onToggleTest={(testId) =>
            setSelectedTests((prev) =>
              prev.includes(testId) ? prev.filter((t) => t !== testId) : [...prev, testId],
            )
          }
          config={config}
          onConfigChange={setConfig}
        />
      </div>
    );
  },
};
