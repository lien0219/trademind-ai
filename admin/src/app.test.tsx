import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { message } from 'antd';
import { request, useModel } from '@umijs/max';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { resetTenantSwitchState } from '@/utils/tenantContext';
import { getBusinessSettings, putBusinessSettings, restoreBusinessSettings } from '@/services/tenantBusinessSettings';
import { setLanguage } from '@/i18n';
import { layout } from './app';
import AppVersion from '@/components/layout/AppVersion';

vi.mock('@/services/tenantBusinessSettings', async () => ({
  ...await vi.importActual<typeof import('@/services/tenantBusinessSettings')>('@/services/tenantBusinessSettings'),
  getBusinessSettings: vi.fn(),
}));

function renderWorkspaceBrand(user?: API.CurrentUser) {
  vi.mocked(useModel).mockReturnValue({ initialState: { currentUser: user } } as never);
  const config = layout({ initialState: { currentUser: user } });
  const menuHeaderRender = config.menuHeaderRender as (
    logoDom: React.ReactNode,
    titleDom: React.ReactNode,
    props?: { collapsed?: boolean; isMobile?: boolean },
  ) => React.ReactNode;
  const brand = menuHeaderRender(null, null, { collapsed: false });
  return brand;
}

const currentUser = (tenantId: number): API.CurrentUser => ({
  id: 'user-1',
  username: 'user@example.test',
  displayName: 'User',
  tenantId,
});

beforeEach(() => {
  vi.mocked(getBusinessSettings).mockReset();
  localStorage.clear();
  setLanguage('zh-CN');
});

afterEach(() => {
  cleanup();
  resetTenantSwitchState();
  setLanguage('zh-CN');
});

describe('workspace sidebar version', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('shows the build version in the expanded sidebar and mobile drawer only', () => {
    vi.stubGlobal('__TM_ADMIN_VERSION__', '1.2.3-rc.1');
    const renderFooter = layout({}).menuFooterRender as (
      props: { collapsed?: boolean; isMobile?: boolean },
    ) => React.ReactElement;
    const { rerender } = render(renderFooter({ collapsed: false }));
    expect(screen.getByText('v1.2.3-rc.1')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '收起侧栏' })).toBeInTheDocument();

    rerender(renderFooter({ collapsed: true }));
    expect(screen.queryByText('v1.2.3-rc.1')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '检查更新' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: '展开侧栏' })).toBeInTheDocument();

    rerender(renderFooter({ isMobile: true }));
    expect(screen.getByText('v1.2.3-rc.1')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '检查更新' })).toBeEnabled();
    expect(screen.queryByRole('button', { name: '收起侧栏' })).not.toBeInTheDocument();
    expect(request).not.toHaveBeenCalled();
  });

  it('checks on demand, suppresses duplicate clicks and keeps the installed version on failure', async () => {
    vi.stubGlobal('__TM_ADMIN_VERSION__', '1.2.3');
    const success = vi.spyOn(message, 'success').mockImplementation(vi.fn());
    const error = vi.spyOn(message, 'error').mockImplementation(vi.fn());
    vi.mocked(request)
      .mockResolvedValueOnce({ code: 0, message: 'ok', data: { version: '1.2.3' } })
      .mockResolvedValueOnce({ code: 50301, message: 'unavailable', data: null })
      .mockResolvedValueOnce({ code: 0, message: 'ok', data: { version: 'invalid' } });
    render(<AppVersion />);
    const button = screen.getByRole('button', { name: '检查更新' });
    fireEvent.click(button);
    expect(button).toBeDisabled();
    fireEvent.click(button);
    await waitFor(() => expect(success).toHaveBeenCalledWith(expect.objectContaining({ content: '已是最新版本' })));
    expect(request).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalledWith('/api/v1/version/latest', { method: 'GET', params: undefined, signal: expect.any(AbortSignal) });
    for (const count of [1, 2]) {
      fireEvent.click(button);
      await waitFor(() => expect(error).toHaveBeenCalledTimes(count));
      expect(button).toBeEnabled();
      expect(screen.getByText('v1.2.3')).toBeInTheDocument();
    }
  });
});

describe('workspace header branding', () => {
  it('reuses the same profile during a responsive remount and invalidates after a settings change', async () => {
    const user = currentUser(42);
    const original = { module: 'branding' as const, version: 1, inherited: false, values: { displayName: 'First brand' } };
    const updated = { ...original, version: 2, values: { displayName: 'Second brand' } };
    vi.mocked(getBusinessSettings).mockResolvedValueOnce(original).mockResolvedValueOnce(updated);
    const desktop = render(renderWorkspaceBrand(user));
    expect(await screen.findByText('First brand')).toBeInTheDocument();
    desktop.unmount();
    const mobile = render(renderWorkspaceBrand(user));
    expect(await screen.findByText('First brand')).toBeInTheDocument();
    expect(getBusinessSettings).toHaveBeenCalledTimes(1);
    mobile.unmount();
    vi.mocked(request).mockResolvedValueOnce({ code: 0, message: 'ok', data: updated });
    await putBusinessSettings('branding', { expectedVersion: 1, values: updated.values });
    render(renderWorkspaceBrand(user));
    expect(await screen.findByText('Second brand')).toBeInTheDocument();
    expect(getBusinessSettings).toHaveBeenCalledTimes(2);
  });

  it('shows tenant branding from the read-only tenant settings endpoint', async () => {
    vi.mocked(getBusinessSettings).mockResolvedValue({
      module: 'branding',
      version: 1,
      inherited: false,
      values: { displayName: 'Acme Trading', logoUrl: 'https://assets.example.test/acme.svg' },
    });

    render(renderWorkspaceBrand(currentUser(42)));

    expect(await screen.findByText('Acme Trading')).toBeInTheDocument();
    expect(document.querySelector('img.tm-app-brand-logo')).toHaveAttribute('src', 'https://assets.example.test/acme.svg');
    expect(getBusinessSettings).toHaveBeenCalledTimes(1);
    expect(getBusinessSettings).toHaveBeenCalledWith('branding');
  });

  it('keeps default branding in the root system workspace without a tenant request', () => {
    render(renderWorkspaceBrand({ ...currentUser(0), isRoot: true }));

    expect(screen.getByText('贸灵')).toBeInTheDocument();
    expect(screen.getByText('TradeMind')).toBeInTheDocument();
    expect(getBusinessSettings).not.toHaveBeenCalled();
  });

  it('uses default branding while the authenticated profile is unavailable', () => {
    render(renderWorkspaceBrand());
    expect(screen.getByText('TradeMind')).toBeInTheDocument();
    expect(getBusinessSettings).not.toHaveBeenCalled();
  });

  it('ignores branding returned after switching to another tenant', async () => {
    let finishFirst!: (value: Awaited<ReturnType<typeof getBusinessSettings>>) => void;
    let finishSecond!: (value: Awaited<ReturnType<typeof getBusinessSettings>>) => void;
    vi.mocked(getBusinessSettings)
      .mockReturnValueOnce(new Promise((resolve) => { finishFirst = resolve; }))
      .mockReturnValueOnce(new Promise((resolve) => { finishSecond = resolve; }));

    const { rerender } = render(renderWorkspaceBrand(currentUser(42)));
    await waitFor(() => expect(getBusinessSettings).toHaveBeenCalledTimes(1));

    rerender(renderWorkspaceBrand(currentUser(84)));
    await waitFor(() => expect(getBusinessSettings).toHaveBeenCalledTimes(2));

    await act(async () => {
      finishSecond({
        module: 'branding', version: 1, inherited: false,
        values: { displayName: 'Current Workspace' },
      });
    });
    expect(await screen.findByText('Current Workspace')).toBeInTheDocument();

    await act(async () => {
      finishFirst({
        module: 'branding', version: 1, inherited: false,
        values: { displayName: 'Previous Workspace' },
      });
    });
    expect(screen.getByText('Current Workspace')).toBeInTheDocument();
    expect(screen.queryByText('Previous Workspace')).not.toBeInTheDocument();
  });

  it.each(['save', 'restore'])('refreshes the header after a successful branding %s', async (action) => {
    const snapshot = { module: 'branding' as const, version: 1, inherited: false, values: { displayName: 'Original workspace' } };
    vi.mocked(getBusinessSettings).mockResolvedValueOnce(snapshot);
    render(renderWorkspaceBrand(currentUser(42)));
    expect(await screen.findByText('Original workspace')).toBeInTheDocument();

    const updated = { ...snapshot, version: 2, values: { displayName: 'Updated workspace' } };
    vi.mocked(getBusinessSettings).mockResolvedValueOnce(updated);
    vi.mocked(request).mockResolvedValueOnce({ code: 0, message: 'ok', data: updated });
    await act(async () => {
      if (action === 'save') await putBusinessSettings('branding', { expectedVersion: 1, values: updated.values });
      else await restoreBusinessSettings('branding', { expectedVersion: 1, targetVersion: 1 });
    });
    expect(await screen.findByText('Updated workspace')).toBeInTheDocument();
  });

  it('preserves business branding verbatim when switching language without refetching', async () => {
    vi.mocked(getBusinessSettings).mockResolvedValue({
      module: 'branding', version: 1, inherited: false, values: { displayName: '设置' },
    });
    render(renderWorkspaceBrand(currentUser(42)));
    expect(await screen.findByText('设置')).toBeInTheDocument();
    act(() => setLanguage('en-US'));
    expect(screen.getByText('设置')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Back to workspace' })).toBeInTheDocument();
    expect(getBusinessSettings).toHaveBeenCalledTimes(1);
  });
});
