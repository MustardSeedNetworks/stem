import type { Meta, StoryObj } from '@storybook/react-vite';
import { SettingsDrawer } from '../SettingsDrawer';

const meta: Meta<typeof SettingsDrawer> = {
  title: 'Components/SettingsDrawer',
  component: SettingsDrawer,
  parameters: { layout: 'fullscreen' },
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof SettingsDrawer>;

export const Default: Story = {
  args: { isOpen: true, onClose: () => {} },
};
