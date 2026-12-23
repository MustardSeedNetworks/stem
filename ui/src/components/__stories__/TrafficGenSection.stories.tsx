import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { LinkSpeedContext } from '../../contexts/LinkSpeedContext';
import { defaultTrafficGenConfig, type TrafficGenConfig } from '../TrafficGenConfigForm';
import { TrafficGenSection } from '../tests/TrafficGenSection';
import { selectedTrafficGenTests } from './storyData';

const meta: Meta<typeof TrafficGenSection> = {
  title: 'Tests/TrafficGenSection',
  component: TrafficGenSection,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof TrafficGenSection>;

export const Default: Story = {
  decorators: [
    (StoryFn) => (
      <LinkSpeedContext.Provider value={{ mbps: 1000 }}>
        <StoryFn />
      </LinkSpeedContext.Provider>
    ),
  ],
  render: () => {
    const [selectedTests, setSelectedTests] = useState<string[]>(selectedTrafficGenTests);
    const [config, setConfig] = useState<TrafficGenConfig>(defaultTrafficGenConfig);

    return (
      <TrafficGenSection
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
