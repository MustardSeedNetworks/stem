import type { Meta, StoryObj } from '@storybook/react-vite';
import { RecoveryForm } from '../recovery/RecoveryForm';

const meta: Meta<typeof RecoveryForm> = {
  title: 'Auth/RecoveryForm',
  component: RecoveryForm,
  parameters: { layout: 'fullscreen' },
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof RecoveryForm>;

export const Default: Story = {
  args: {
    onRecoveryComplete: () => {},
    onBackToLogin: () => {},
    expiresAt: new Date(Date.now() + 10 * 60 * 1000).toISOString(),
    tokenStep: {
      file: '/var/lib/stem/recovery/recovery-token',
      command: 'sudo -u stem cat /var/lib/stem/recovery/recovery-token',
      shell: 'posix',
    },
  },
};
