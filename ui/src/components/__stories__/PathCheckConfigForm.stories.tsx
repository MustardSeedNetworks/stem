import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import {
  defaultPathCheckConfig,
  type PathCheckConfig,
  PathCheckConfigForm,
} from '../PathCheckConfigForm';
import { selectedPathCheckTests } from './storyData';

const meta: Meta<typeof PathCheckConfigForm> = {
  title: 'Components/PathCheckConfigForm',
  component: PathCheckConfigForm,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof PathCheckConfigForm>;

export const Default: Story = {
  render: () => {
    const [config, setConfig] = useState<PathCheckConfig>(defaultPathCheckConfig);
    return (
      <PathCheckConfigForm
        config={config}
        setConfig={setConfig}
        selectedTests={selectedPathCheckTests}
      />
    );
  },
};
