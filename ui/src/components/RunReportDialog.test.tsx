/**
 * The Create report dialog: what it asks the daemon for, what it remembers, and
 * what it says without Pro or when the daemon refuses.
 */
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n';
import { RunReportDialog } from './RunReportDialog';

const authFetch = vi.hoisted(() => vi.fn());
const license = vi.hoisted(() => ({ features: ['reports'], known: true }));

vi.mock('../stores/auth-store', () => ({ authFetch }));
vi.mock('../contexts/LicenseContext', () => ({
  useLicense: () => ({
    loading: false,
    status: license.known ? { features: license.features } : null,
    hasFeature: (feature: string) => license.features.includes(feature),
  }),
}));

const pdf = (): Response =>
  new Response('%PDF-1.7', {
    headers: {
      'Content-Type': 'application/pdf',
      'Content-Disposition': 'attachment; filename="stem-report-20261222T160431Z.pdf"',
    },
  });

function saved(): () => string[] {
  vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:report');
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined);
  const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
  return () => click.mock.contexts.map((link) => (link as HTMLAnchorElement).download);
}

const create = (): HTMLElement => screen.getByTestId('run-report-create');
const sent = (): unknown => JSON.parse(String(authFetch.mock.lastCall?.[1]?.body));

beforeEach(() => {
  localStorage.clear();
  license.features = ['reports'];
  license.known = true;
  authFetch.mockReset().mockImplementation(() => Promise.resolve(pdf()));
});

afterEach(async () => {
  cleanup();
  vi.restoreAllMocks();
  await i18n.changeLanguage('en');
});

describe('RunReportDialog', () => {
  it('asks for the report as chosen, saves it under its name and closes', async () => {
    const names = saved();
    const onClose = vi.fn();
    render(
      <RunReportDialog
        endpoint="/api/v1/runs/run-1/report"
        subject="udp_probe"
        onClose={onClose}
      />,
    );

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Language' }), 'Español');
    await userEvent.type(screen.getByRole('textbox', { name: 'Customer' }), 'Example Clinic');
    await userEvent.click(create());

    await waitFor(() => expect(onClose).toHaveBeenCalledOnce());
    expect(authFetch.mock.lastCall?.[0]).toBe('/api/v1/runs/run-1/report');
    expect(sent()).toEqual({ language: 'es', paper: 'letter', customer: 'Example Clinic' });
    expect(names()).toEqual(['stem-report-20261222T160431Z.pdf']);
  });

  it('starts on Letter, remembers A4, and keeps nothing else', async () => {
    saved();
    const first = render(
      <RunReportDialog
        endpoint="/api/v1/runs/run-1/report"
        subject="udp_probe"
        onClose={vi.fn()}
      />,
    );
    expect(screen.getByRole('combobox', { name: 'Paper size' })).toHaveDisplayValue('Letter');
    await userEvent.type(screen.getByRole('textbox', { name: 'Site' }), 'Riverside');
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Paper size' }), 'A4');
    await userEvent.click(create());
    first.unmount();

    render(
      <RunReportDialog
        endpoint="/api/v1/runs/run-2/report"
        subject="udp_probe"
        onClose={vi.fn()}
      />,
    );
    expect(screen.getByRole('combobox', { name: 'Paper size' })).toHaveDisplayValue('A4');
    expect(screen.getByRole('textbox', { name: 'Site' })).toHaveValue('');
  });

  it('starts in the language of the interface', async () => {
    await i18n.changeLanguage('es');
    render(
      <RunReportDialog
        endpoint="/api/v1/runs/run-1/report"
        subject="udp_probe"
        onClose={vi.fn()}
      />,
    );
    expect(screen.getByRole('dialog', { name: 'Crear un informe en PDF' })).toBeVisible();
    expect(screen.getByRole('combobox', { name: 'Idioma' })).toHaveDisplayValue('Español');
    expect(screen.getByRole('combobox', { name: 'Tamaño del papel' })).toHaveDisplayValue('Carta');
  });

  it('shows why the daemon refused and stays open', async () => {
    authFetch.mockResolvedValue(
      new Response(
        JSON.stringify({
          code: 'precondition',
          message: 'Another version of Stem recorded this run.',
          hint: 'Run the test again, then make the report from the new run.',
        }),
        { status: 422, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    const onClose = vi.fn();
    render(
      <RunReportDialog
        endpoint="/api/v1/runs/run-1/report"
        subject="udp_probe"
        onClose={onClose}
      />,
    );
    await userEvent.click(create());

    const error = await screen.findByTestId('run-report-error');
    expect(error).toHaveTextContent('Another version of Stem recorded this run.');
    expect(error).toHaveTextContent('Run the test again');
    expect(onClose).not.toHaveBeenCalled();
  });

  it('says what it is a report of', () => {
    render(<RunReportDialog endpoint="/x" subject="mef · 22/12/2026" onClose={vi.fn()} />);
    expect(screen.getByRole('dialog')).toHaveTextContent('mef · 22/12/2026');
  });

  it('marks the refused field, explains it and puts the cursor in it', async () => {
    authFetch.mockResolvedValue(
      new Response(
        JSON.stringify({
          code: 'invalid_input',
          message: 'The report cannot print every character in the site.',
          hint: 'Write it on one line in Latin, Greek or Cyrillic letters, without emoji.',
          field: 'site',
        }),
        { status: 400, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    render(<RunReportDialog endpoint="/x" subject="udp_probe" onClose={vi.fn()} />);
    const site = screen.getByRole('textbox', { name: 'Site' });
    await userEvent.type(site, 'Clinic');
    await userEvent.click(create());

    await waitFor(() => expect(site).toBeInvalid());
    expect(site).toHaveFocus();
    expect(site).toHaveAccessibleDescription(/cannot print every character in the site/);
    expect(screen.getByRole('textbox', { name: 'Customer' })).toBeValid();

    authFetch.mockImplementation(() => new Promise(() => undefined));
    await userEvent.click(create());
    expect(site).toBeValid();
  });

  it('says how to get Pro instead of asking the daemon', async () => {
    license.features = ['reflector'];
    render(
      <RunReportDialog
        endpoint="/api/v1/runs/run-1/report"
        subject="udp_probe"
        onClose={vi.fn()}
      />,
    );
    expect(screen.getByTestId('run-report-needs-pro')).toHaveTextContent('Settings > License');
    expect(screen.getByTestId('run-report-needs-pro')).not.toHaveTextContent('trial');
    expect(create()).toBeDisabled();
    await userEvent.type(screen.getByRole('textbox', { name: 'Customer' }), 'x{Enter}');
    expect(authFetch).not.toHaveBeenCalled();
  });

  it('leaves the decision to the daemon while the license is unknown', () => {
    license.features = [];
    license.known = false;
    render(
      <RunReportDialog
        endpoint="/api/v1/runs/run-1/report"
        subject="udp_probe"
        onClose={vi.fn()}
      />,
    );
    expect(create()).toBeEnabled();
  });
});
