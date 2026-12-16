/**
 * SetupWizard tests.
 *
 * This is the only way into a fresh stem, so its failure modes are the
 * expensive ones: a submit that never settles strands the operator on a
 * disabled button with no error and no retry, and a role chosen here is the
 * role the box runs as until someone changes it.
 */
import type { HostStep } from '@mustardseednetworks/auth-ui/hoststep';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { RoleContextValue } from '../../contexts/RoleContext';
import * as http from '../../utils/http';
import { SetupWizard } from './SetupWizard';

const { roleContext } = vi.hoisted(() => ({
  roleContext: { current: null as unknown as RoleContextValue },
}));

vi.mock('../../contexts/RoleContext', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../contexts/RoleContext')>()),
  useRole: () => roleContext.current,
}));

const GOOD_PASSWORD = 'correct-horse-battery';

const SETUP_CODE_STEP: HostStep = {
  file: '/var/lib/stem/setup/setup-code',
  command: 'sudo -u stem cat /var/lib/stem/setup/setup-code',
  shell: 'posix',
};

function renderWizard(props: Partial<Parameters<typeof SetupWizard>[0]> = {}) {
  const onComplete = vi.fn();
  const onLogin = vi.fn().mockResolvedValue({ ok: true });
  const setRole = vi.fn();

  roleContext.current = {
    role: 'reflector',
    setRole,
    isSwitchingRole: false,
    roleSwitchError: null,
    clearRoleSwitchError: vi.fn(),
  };

  render(
    <SetupWizard
      onComplete={onComplete}
      onLogin={onLogin}
      setupCodeStep={SETUP_CODE_STEP}
      {...props}
    />,
  );
  return { onComplete, onLogin, setRole };
}

async function fillToken(token = 'token-abc') {
  await userEvent.type(screen.getByTestId('setup-token'), token);
}

async function fillPassword(password = GOOD_PASSWORD) {
  await fillToken();
  await userEvent.type(screen.getByLabelText(/^password$/i), password);
  await userEvent.type(screen.getByLabelText(/confirm password/i), password);
}

function radio(value: string): HTMLInputElement {
  const found = screen.getAllByRole('radio').find((el) => (el as HTMLInputElement).value === value);
  if (!found) {
    throw new Error(`no radio with value ${value}`);
  }
  return found as HTMLInputElement;
}

function submit() {
  return userEvent.click(screen.getByRole('button', { name: /complete setup/i }));
}

describe('SetupWizard — completing setup', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, json: async () => ({}) }));
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    cleanup();
  });

  it('shows the command that prints the setup token on the host', () => {
    renderWizard();

    expect(screen.getByTestId('setup-code-step-command')).toHaveTextContent(
      SETUP_CODE_STEP.command,
    );
  });

  it('posts the password with the setup token the operator pasted', async () => {
    renderWizard();
    await fillPassword();
    await submit();

    await waitFor(() => {
      expect(vi.mocked(fetch)).toHaveBeenCalledWith(
        '/api/v1/setup/complete',
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify({
            username: 'admin',
            password: GOOD_PASSWORD,
            setupToken: 'token-abc',
          }),
        }),
      );
    });
  });

  it('persists the role the operator picked, not the one it started on', async () => {
    const { setRole } = renderWizard();
    await userEvent.click(radio('test_master'));
    await fillPassword();
    await submit();

    await waitFor(() => {
      expect(setRole).toHaveBeenCalledWith('test_master');
    });
  });

  it('logs in with the new password and hands control back', async () => {
    const { onLogin, onComplete } = renderWizard({ username: 'operator' });
    await fillPassword();
    await submit();

    await waitFor(() => {
      expect(onLogin).toHaveBeenCalledWith('operator', GOOD_PASSWORD);
    });
    expect(onComplete).toHaveBeenCalledTimes(1);
  });

  it('still leaves the wizard when setup succeeded but the auto-login did not', async () => {
    const { onComplete } = renderWizard({
      onLogin: vi.fn().mockResolvedValue({
        ok: false,
        error: { code: 'unauthenticated', message: 'login failed' },
      }),
    });
    await fillPassword();
    await submit();

    // The reason is kept by the auth store and shown on the sign-in screen the
    // wizard hands over to.
    await waitFor(() => {
      expect(onComplete).toHaveBeenCalledTimes(1);
    });
    // The password is already set — trapping the operator here would leave
    // them with no way in at all.
    expect(onComplete).toHaveBeenCalledTimes(1);
  });
});

describe('SetupWizard — validation and errors', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    cleanup();
  });

  it('refuses to submit without the setup token', async () => {
    vi.stubGlobal('fetch', vi.fn());
    renderWizard();
    await userEvent.type(screen.getByLabelText(/^password$/i), GOOD_PASSWORD);
    await userEvent.type(screen.getByLabelText(/confirm password/i), GOOD_PASSWORD);
    await submit();

    await waitFor(() => {
      expect(screen.getByText(/setup token is required/i)).toBeInTheDocument();
    });
    expect(vi.mocked(fetch)).not.toHaveBeenCalled();
  });

  it('refuses mismatched passwords without calling the server', async () => {
    vi.stubGlobal('fetch', vi.fn());
    renderWizard();
    await fillToken();
    await userEvent.type(screen.getByLabelText(/^password$/i), GOOD_PASSWORD);
    await userEvent.type(screen.getByLabelText(/confirm password/i), 'something-else-entirely');
    await submit();

    await waitFor(() => {
      expect(screen.getByText(/do not match/i)).toBeInTheDocument();
    });
    // Before the schema fix this submitted anyway, with a body carrying only
    // the setup token and no password at all.
    expect(vi.mocked(fetch)).not.toHaveBeenCalled();
  });

  it('refuses a password below the backend minimum without calling the server', async () => {
    vi.stubGlobal('fetch', vi.fn());
    renderWizard();
    await fillPassword('short');
    await submit();

    await waitFor(() => {
      expect(screen.getByText(/at least 12 characters/i)).toBeInTheDocument();
    });
    expect(vi.mocked(fetch)).not.toHaveBeenCalled();
  });

  it("shows the server's own reason for rejecting the setup", async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              code: 'invalid_input',
              message: 'setup token already used',
              hint: 'Read the new code from the file named on this page.',
              field: 'setupToken',
              requestId: 'req-setup-1',
            }),
            { status: 400, headers: { 'Content-Type': 'application/json' } },
          ),
        ),
      ),
    );
    renderWizard();
    await fillPassword();
    await submit();

    await waitFor(() => {
      expect(screen.getByTestId('action-error')).toHaveTextContent('setup token already used');
    });
    expect(screen.getByTestId('action-error-hint')).toHaveTextContent('Read the new code');
    expect(screen.getByTestId('action-error-request-id')).toHaveTextContent('req-setup-1');
  });

  it('gives the setup request a deadline', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: async () => ({}) });
    vi.stubGlobal('fetch', fetchMock);
    renderWizard();
    await fillPassword();
    await submit();

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled();
    });
    const init = fetchMock.mock.calls[0][1] as RequestInit;
    expect(init.signal).toBeInstanceOf(AbortSignal);
  });

  it('reports a hung server instead of leaving the button disabled forever', async () => {
    // The deadline is driven for real. Hand-building an error named
    // TimeoutError would test a shape neither engine produces for an aborted
    // fetch -- Chromium raises TimeoutError, WebKit AbortError -- and agree
    // with an implementation that is wrong on Safari.
    const controller = new AbortController();
    vi.spyOn(http, 'requestDeadline').mockReturnValue(controller.signal);
    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation(() => {
        controller.abort();
        return Promise.reject(new DOMException('Fetch is aborted', 'AbortError'));
      }),
    );
    renderWizard();
    await fillPassword();
    await submit();

    await waitFor(() => {
      expect(screen.getByTestId('action-error')).toHaveTextContent(/did not answer in time/i);
    });
    expect(screen.getByRole('button', { name: /complete setup/i })).toBeEnabled();
  });

  it('reports an unreachable server distinctly from one that did not answer', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')));
    renderWizard();
    await fillPassword();
    await submit();

    await waitFor(() => {
      expect(screen.getByTestId('action-error')).toHaveTextContent(/could not reach the server/i);
    });
  });
});

describe('SetupWizard — generated password', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    cleanup();
  });

  it('shows the suggested password in the clear so it can be saved', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, json: async () => ({}) }));
    renderWizard({ suggestedPassword: 'generated-passphrase-1' });

    await userEvent.click(radio('generated'));

    // A password the operator has one chance to save is useless behind dots.
    expect(screen.getByText('generated-passphrase-1')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /copy password/i })).toBeInTheDocument();
  });

  it('submits the generated password, not an empty one', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, json: async () => ({}) }));
    renderWizard({ suggestedPassword: 'generated-passphrase-1' });

    await fillToken();
    await userEvent.click(radio('generated'));
    await submit();

    await waitFor(() => {
      expect(vi.mocked(fetch)).toHaveBeenCalledWith(
        '/api/v1/setup/complete',
        expect.objectContaining({
          body: JSON.stringify({
            username: 'admin',
            password: 'generated-passphrase-1',
            setupToken: 'token-abc',
          }),
        }),
      );
    });
  });

  it('clears the generated value when the operator switches back to a custom one', async () => {
    vi.stubGlobal('fetch', vi.fn());
    renderWizard({ suggestedPassword: 'generated-passphrase-1' });

    await userEvent.click(radio('generated'));
    await userEvent.click(radio('custom'));

    expect((screen.getByLabelText(/^password$/i) as HTMLInputElement).value).toBe('');
    expect((screen.getByLabelText(/confirm password/i) as HTMLInputElement).value).toBe('');
  });

  it('offers no generated option when the server suggested nothing', () => {
    vi.stubGlobal('fetch', vi.fn());
    renderWizard();

    expect(screen.getAllByRole('radio').map((el) => (el as HTMLInputElement).value)).not.toContain(
      'generated',
    );
  });
});

describe('SetupWizard — administrator username', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, json: async () => ({}) }));
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    cleanup();
  });

  it('claims the name the operator typed and signs in as it', async () => {
    const { onLogin } = renderWizard();
    const field = screen.getByTestId('setup-username');
    expect(field).toHaveValue('admin');
    await userEvent.clear(field);
    await userEvent.type(field, 'netops');
    await fillPassword();
    await submit();

    await waitFor(() => {
      expect(vi.mocked(fetch)).toHaveBeenCalledWith(
        '/api/v1/setup/complete',
        expect.objectContaining({
          body: JSON.stringify({
            username: 'netops',
            password: GOOD_PASSWORD,
            setupToken: 'token-abc',
          }),
        }),
      );
    });
    await waitFor(() => expect(onLogin).toHaveBeenCalledWith('netops', GOOD_PASSWORD));
  });

  it('refuses a name with a space before posting anything', async () => {
    renderWizard();
    const field = screen.getByTestId('setup-username');
    await userEvent.clear(field);
    await userEvent.type(field, 'net ops');
    await fillPassword();
    await submit();

    expect(await screen.findByText(/cannot contain spaces/i)).toBeInTheDocument();
    expect(vi.mocked(fetch)).not.toHaveBeenCalled();
  });
});
