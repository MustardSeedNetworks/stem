import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { defaultProbeConfig, type ProbeConfig, ProbeConfigForm } from '../ProbeConfigForm';
import { selectedProbeTests } from './storyData';

const meta: Meta<typeof ProbeConfigForm> = {
  title: 'Components/ProbeConfigForm',
  component: ProbeConfigForm,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof ProbeConfigForm>;

export const Default: Story = {
  render: () => {
    const [config, setConfig] = useState<ProbeConfig>(defaultProbeConfig);
    return (
      <ProbeConfigForm config={config} setConfig={setConfig} selectedTests={selectedProbeTests} />
    );
  },
};
