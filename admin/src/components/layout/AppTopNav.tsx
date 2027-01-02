import { useLanguage } from '@/i18n/useLanguage';
import type { CSSProperties } from "react";
import {
  ApartmentOutlined,
  CheckOutlined,
  CloseOutlined,
  DownOutlined,
  GithubOutlined,
  LoadingOutlined,
  LogoutOutlined,
  RightOutlined,
  SafetyOutlined,
  SearchOutlined,
  TeamOutlined,
  GlobalOutlined,
} from "@ant-design/icons";
import { history } from "@umijs/max";
import { Avatar, Button, Dropdown, Empty, Input, Popover, Select, Spin, message } from "antd";
import { useCallback, useEffect, useRef, useState } from "react";
import { canAccessPath, canOpenSecuritySettings } from "@/utils/menuAccess";
import { SECURITY_DEVICES_PATH } from "@/constants/securitySettings";
import { queryAuthTenants, switchAuthTenant, type AuthTenant } from "@/services/tenants";
import {
  installTenantSwitchListener,
  captureTenantContext,
  isTenantContextCurrent,
  isTenantSwitching,
  subscribeTenantSwitch,
  switchTenantAndReload,
} from "@/utils/tenantContext";
import ThemeToggleButton from "./ThemeToggleButton";
import { languageNames, supportedLanguages, type AppLanguage } from "@/i18n/dictionaries";
import { setLanguage, tr, trFormat } from "@/i18n";
import { getJSON, putJSON } from "@/services/request";
import { visibleWorkspaceOptions, workspaceDisplayName, workspaceLandingPath } from "@/utils/tenantWorkspace";
import "./AppTopNav.less";

const TRADEMIND_GITHUB_URL = "https://github.com/lien0219/trademind-ai";

const avatarStyle: CSSProperties = {
  color: "var(--ant-color-primary)",
  background: "var(--ant-color-primary-bg)",
  fontWeight: 600,
};

export function resolveUserLabels(user?: API.CurrentUser) {
  const displayName = user?.displayName?.trim() || tr("管理员");
  const email = user?.email?.trim() || "";
  const username = user?.username?.trim() || "";
  const loginId = email || username;

  if (displayName.includes("@") && loginId && displayName === loginId) {
    const local = displayName.split("@")[0]?.trim() || displayName;
    return {
      primary: local,
      secondary: displayName,
      initial: local.slice(0, 1).toUpperCase(),
    };
  }

  return {
    primary: displayName,
    secondary: loginId && loginId !== displayName ? loginId : "",
    initial: displayName.slice(0, 1).toUpperCase(),
  };
}

const WORKSPACE_ROLE_LABELS: Record<string, string> = {
  admin: "管理员",
  owner: "企业所有者",
  operator: "运营",
  readonly: "只读",
  reviewer: "审核",
};

function workspaceRoleLabel(role: string): string {
  const label = WORKSPACE_ROLE_LABELS[role.toLowerCase()];
  return label ? tr(label) : role;
}

type AppTopNavProps = {
  user?: API.CurrentUser;
  onLogout: () => void | Promise<void>;
  showThemeToggle?: boolean;
};

function TenantSwitcher({ user }: { user: API.CurrentUser }) {
  useLanguage();
  const [open, setOpen] = useState(false);
  const [keyword, setKeyword] = useState("");
  const [tenants, setTenants] = useState<AuthTenant[]>([]);
  const [currentTenantId, setCurrentTenantId] = useState<number | undefined>(user.tenantId);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState(false);
  const [switchingTenantId, setSwitchingTenantId] = useState<number | null>(null);

  const revision = useRef(0);
  const loadTenants = useCallback(async () => {
    const request = ++revision.current;
    const context = captureTenantContext();
    const currentRequest = () => revision.current === request && isTenantContextCurrent(context);
    setLoading(true);
    setLoadError(false);
    try {
      const result = await queryAuthTenants();
      if (!currentRequest()) return;
      if (result.currentTenantId != null && result.currentTenantId !== user.tenantId) {
        setTenants([]);
        setLoadError(true);
        return;
      }
      setTenants(result.items || []);
      setCurrentTenantId(result.currentTenantId ?? user.tenantId);
    } catch {
      if (!currentRequest()) return;
      setTenants([]);
      setLoadError(true);
    } finally {
      if (currentRequest()) setLoading(false);
    }
  }, [user.tenantId]);

  useEffect(() => {
    if (open && user.tenantId != null) void loadTenants();
    return () => { ++revision.current; };
  }, [open, loadTenants, user.tenantId]);

  const sourceTenantId = user.tenantId;
  if (sourceTenantId == null) return null;

  const needle = keyword.trim().toLowerCase();
  const availableWorkspaces = visibleWorkspaceOptions(tenants, user.isRoot === true);
  const visibleTenants = availableWorkspaces.filter((tenant) =>
    !needle || `${workspaceDisplayName(tenant)} ${tenant.code}`.toLowerCase().includes(needle),
  );
  const current = availableWorkspaces.find((tenant) => tenant.id === currentTenantId);
  const currentLabel = current ? workspaceDisplayName(current) :
    (user.tenantId === 0 ? tr("系统控制台") : (user.tenantName?.trim() || (user.isRoot === true ? tr("Root 工作台") : tr("当前企业"))));
  const businessTenants = availableWorkspaces.filter((tenant) => tenant.id > 0);
  const isSystemWorkspace = user.tenantId === 0;

  const selectTenant = async (tenant: AuthTenant) => {
    if (tenant.id === currentTenantId || switchingTenantId !== null) return;
    setSwitchingTenantId(tenant.id);
    try {
      await switchTenantAndReload(tenant.id, switchAuthTenant, workspaceLandingPath(sourceTenantId, tenant.id));
    } catch (error) {
      setSwitchingTenantId(null);
      message.error((error as Error)?.message || tr("租户切换失败，请重试"));
    }
  };

  // Ant Design disables the trigger when the overlay has no content.
  const content = !open ? <></> : (
    <div className="tm-tenant-switcher__panel">
      <div className="tm-tenant-switcher__header">
        <span className="tm-tenant-switcher__header-icon" aria-hidden="true">
          <ApartmentOutlined />
        </span>
        <span className="tm-tenant-switcher__header-copy">
          <strong>{tr("切换工作空间")}</strong>
        </span>
        <button
          type="button"
          className="tm-tenant-switcher__close"
          aria-label={tr("关闭工作空间菜单")}
          onClick={() => setOpen(false)}
        >
          <CloseOutlined aria-hidden="true" />
        </button>
      </div>
      <div className="tm-tenant-switcher__body">
        {isSystemWorkspace && user.isRoot !== true ? (
          <div className="tm-tenant-switcher__hint">{tr("平台管理和企业业务权限相互独立，仅能进入已授权的企业。")}</div>
        ) : null}
        <Input
          className="tm-tenant-switcher__search"
          allowClear
          prefix={<SearchOutlined aria-hidden="true" />}
          value={keyword}
          placeholder={tr("搜索组织名称或标识")}
          aria-label={tr("搜索企业")}
          onChange={(event) => setKeyword(event.target.value)}
        />
        <div className="tm-tenant-switcher__list-heading">
          <span>{tr("可访问的工作空间")}</span>
          {!loading && !loadError ? <span>{trFormat('{count} 个', { count: availableWorkspaces.length })}</span> : null}
        </div>
        <div className="tm-tenant-switcher__list" role="listbox" aria-label={tr("可访问企业")}>
          {loading ? (
            <div className="tm-tenant-switcher__state"><Spin size="small" />{tr("正在加载工作空间…")}</div>
          ) : loadError ? (
            <div className="tm-tenant-switcher__state">
              <span>{tr("工作空间加载失败")}</span>
              <Button type="link" size="small" onClick={() => void loadTenants()}>{tr("重新加载")}</Button>
            </div>
          ) : visibleTenants.length ? (
            visibleTenants.map((tenant) => {
              const selected = tenant.id === currentTenantId;
              const isRootWorkspace = tenant.code === "root-workspace";
              const unavailable = tenant.status !== "active";
              return (
                <button
                  type="button"
                  key={tenant.id}
                  role="option"
                  aria-selected={selected}
                  className={`tm-tenant-switcher__item${selected ? " is-current" : ""}`}
                  disabled={unavailable || switchingTenantId !== null}
                  onClick={() => void selectTenant(tenant)}
                  title={workspaceDisplayName(tenant)}
                >
                  <span className={`tm-tenant-switcher__item-icon${isRootWorkspace ? " is-root" : ""}`} aria-hidden="true">
                    <ApartmentOutlined />
                  </span>
                  <span className="tm-tenant-switcher__item-main">
                    <strong>{workspaceDisplayName(tenant)}</strong>
                    <span title={tenant.code}>{tenant.code} · {workspaceRoleLabel(tenant.role)}</span>
                  </span>
                  {switchingTenantId === tenant.id ? (
                    <LoadingOutlined spin aria-label={tr("切换中")} className="tm-tenant-switcher__item-action" />
                  ) : selected ? (
                    <span className="tm-tenant-switcher__current" aria-label={tr("当前工作空间")}>
                      <CheckOutlined aria-hidden="true" />{tr("当前")}</span>
                  ) : unavailable ? (
                    <span className="tm-tenant-switcher__unavailable">{tr("不可用")}</span>
                  ) : (
                    <RightOutlined className="tm-tenant-switcher__item-action" aria-hidden="true" />
                  )}
                </button>
              );
            })
          ) : (
            <div className="tm-tenant-switcher__empty">
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description={needle ? tr("没有匹配的工作空间") : tr("暂无可访问工作空间")}
              />
            </div>
          )}
        </div>
        {!loading && !loadError && isSystemWorkspace && businessTenants.length === 0 ? (
          <div className="tm-tenant-switcher__hint">{tr("尚未加入企业，企业管理员可以邀请你加入。")}{user.platformOperator === true ? (
              <Button size="small" type="link" onClick={() => { setOpen(false); history.push("/platform/tenants"); }}>{tr("前往租户管理")}</Button>
            ) : null}
          </div>
        ) : null}
      </div>
      <div className="tm-tenant-switcher__footer" role="status" aria-live="polite">
        {switchingTenantId !== null ? (
          <><LoadingOutlined spin aria-hidden="true" />{tr("正在切换，工作台即将刷新…")}</>
        ) : (
          <>{tr("切换后将显示所选组织的业务数据")}</>
        )}
      </div>
    </div>
  );

  return (
    <Popover
      open={open}
      onOpenChange={(nextOpen) => {
        setOpen(nextOpen);
        if (nextOpen) {
          setLoading(true);
          setLoadError(false);
        } else {
          setKeyword("");
        }
      }}
      trigger="click"
      placement="bottomRight"
      content={content}
      arrow={false}
      overlayClassName="tm-tenant-switcher-popover"
      overlayStyle={{ width: 376, maxWidth: "calc(100vw - 24px)" }}
    >
      <button
        type="button"
        className={`tm-app-top-nav__tenant${open ? " is-open" : ""}`}
        aria-label={`${isSystemWorkspace || user.isRoot === true ? tr("当前工作空间") : tr("当前企业")} ${currentLabel}`}
        aria-haspopup="listbox"
        aria-expanded={open}
        title={currentLabel}
      >
        <span className="tm-app-top-nav__tenant-icon" aria-hidden="true">
          <ApartmentOutlined />
        </span>
        <span className="tm-app-top-nav__tenant-copy">
          <span className="tm-app-top-nav__tenant-name" title={currentLabel}>{currentLabel}</span>
        </span>
        <DownOutlined className="tm-app-top-nav__tenant-chevron" aria-hidden="true" />
      </button>
    </Popover>
  );
}

function TenantSwitchOverlay() {
  useLanguage();
  const [visible, setVisible] = useState(isTenantSwitching());
  useEffect(() => {
    const unsubscribe = subscribeTenantSwitch(setVisible);
    const teardown = installTenantSwitchListener();
    return () => {
      unsubscribe();
      teardown();
    };
  }, []);
  return visible ? (
    <div className="tm-tenant-switch-overlay" role="status" aria-live="polite">
      <Spin size="small" />
      <span>{tr("正在切换企业，正在刷新工作区")}</span>
    </div>
  ) : null;
}

export default function AppTopNav({
  user,
  onLogout,
  showThemeToggle = true,
}: AppTopNavProps) {
  const [isMenuOpen, setIsMenuOpen] = useState(false);
  const language = useLanguage();
  const languagePending = useRef(false);
  const [changingLanguage, setChangingLanguage] = useState(false);
  const changeLanguage = async (next: AppLanguage) => {
    if (next === language || languagePending.current) return;
    languagePending.current = true;
    setChangingLanguage(true);
    const context = captureTenantContext();
    if ((user?.tenantId ?? 0)>0) {
      try {
        const snapshot = await getJSON<{values:{language:string;theme:string;dateFormat:string};version:number}>("/api/v1/tenant/preferences");
        await putJSON("/api/v1/tenant/preferences",{
          expectedVersion:snapshot.version,
          values:{...snapshot.values,language:next},
        });
      } catch {
        if (isTenantContextCurrent(context)) message.warning(tr("语言偏好同步失败，请重试"));
        languagePending.current = false;
        setChangingLanguage(false);
        return;
      }
    }
    if (isTenantContextCurrent(context)) {
      setLanguage(next);
    }
    languagePending.current = false;
    setChangingLanguage(false);
  };

  if (!user) {
    return <nav className="tm-app-top-nav" aria-label={tr("内容导航栏")} />;
  }

  const { primary, secondary, initial } = resolveUserLabels(user);
  const account = secondary || user.username || tr("管理员");
  const canManageUsers = canAccessPath(
    "/settings/users",
    user.role,
    user.permissions,
    user.platformOperator === true,
    user.tenantId,
    user.isRoot === true,
  );

  const closeAndNavigate = (path: string) => {
    setIsMenuOpen(false);
    history.push(path);
  };

  return (
    <nav className="tm-app-top-nav" aria-label={tr("内容导航栏")}>
      <TenantSwitchOverlay />
      <TenantSwitcher key={JSON.stringify([user.id, user.tenantId, user.isRoot])} user={user} />
      <div className="tm-app-top-nav__language">
        <GlobalOutlined className="tm-app-top-nav__language-icon" aria-hidden="true" />
        <Select
          className="tm-app-top-nav__language-select"
          aria-label={tr("语言")}
          loading={changingLanguage}
          disabled={changingLanguage}
          value={language}
          onChange={(next: AppLanguage) => void changeLanguage(next)}
          options={supportedLanguages.map(value=>({value,label:languageNames[value]}))}
          variant="borderless"
        />
      </div>
      {showThemeToggle ? (
        <ThemeToggleButton className="tm-app-top-nav__theme-toggle" />
      ) : null}
      <Dropdown
        menu={{
          items: [
            ...(canOpenSecuritySettings(user)
              ? [{
                  key: "account-security",
                  icon: <SafetyOutlined aria-hidden="true" />,
                  label: tr("账号安全"),
                  onClick: () => closeAndNavigate(SECURITY_DEVICES_PATH),
                }]
              : []),
            ...(user.tenantId != null && user.tenantId > 0
              ? [
                  {
                    key: "tenant-settings",
                    icon: <ApartmentOutlined aria-hidden="true" />,
                    label: tr("企业信息与设置"),
                    onClick: () => closeAndNavigate("/tenant/settings"),
                  },
                  ...(canManageUsers
                    ? [
                        {
                          key: "tenant-members",
                          icon: <TeamOutlined aria-hidden="true" />,
                          label: tr("企业成员与邀请"),
                          onClick: () => closeAndNavigate("/tenant/members"),
                        },
                      ]
                    : []),
                ]
              : []),
            ...(user.platformOperator === true
              ? [
                  {
                    key: "platform-tenants",
                    icon: <ApartmentOutlined aria-hidden="true" />,
                    label: tr("平台租户管理"),
                    onClick: () => closeAndNavigate("/platform/tenants"),
                  },
                ]
              : []),
            ...(canManageUsers
              ? [
                  {
                    key: "users",
                    icon: <TeamOutlined aria-hidden="true" />,
                    label: tr("用户与权限"),
                    onClick: () => closeAndNavigate("/settings/users"),
                  },
                ]
              : []),
            {
              key: "github",
              icon: <GithubOutlined aria-hidden="true" />,
              label: "GitHub",
              onClick: () => {
                setIsMenuOpen(false);
                window.open(
                  TRADEMIND_GITHUB_URL,
                  "_blank",
                  "noopener,noreferrer",
                );
              },
            },
            { type: "divider" },
            {
              key: "logout",
              danger: true,
              icon: (
                <LogoutOutlined
                  className="tm-app-account-dropdown__logout-icon"
                  aria-hidden="true"
                />
              ),
              label: (
                <span className="tm-app-account-dropdown__label">
                  <span className="tm-app-account-dropdown__title">
                    {tr("退出登录")}
                  </span>
                </span>
              ),
              onClick: () => {
                setIsMenuOpen(false);
                void onLogout();
              },
            },
          ],
        }}
        popupRender={(menu) => (
          <div className="tm-app-account-dropdown__panel">
            <div className="tm-app-account-dropdown__profile">
              <Avatar
                size={40}
                className="tm-app-account-dropdown__profile-avatar"
                style={avatarStyle}
              >
                {initial}
              </Avatar>
              <span className="tm-app-account-dropdown__profile-meta">
                <span className="tm-app-account-dropdown__profile-name" title={primary}>
                  {primary}
                </span>
                <span
                  className="tm-app-account-dropdown__profile-account"
                  title={account}
                >
                  {account}
                </span>
              </span>
            </div>
            {menu}
          </div>
        )}
        open={isMenuOpen}
        onOpenChange={setIsMenuOpen}
        overlayClassName="tm-app-account-dropdown"
        placement="bottomRight"
        trigger={["click"]}
        overlayStyle={{ width: 252, maxWidth: "calc(100vw - 16px)" }}
      >
        <button
          type="button"
          className="tm-app-top-nav__user"
          aria-label={trFormat('当前用户 {name}', { name: primary })}
          title={account}
          aria-haspopup="menu"
          aria-expanded={isMenuOpen}
        >
          <Avatar
            size={32}
            className="tm-app-top-nav__avatar"
            style={avatarStyle}
          >
            {initial}
          </Avatar>
          <span className="tm-app-top-nav__user-meta">
            <span className="tm-app-top-nav__user-name" title={primary}>
              {primary}
            </span>
          </span>
          <DownOutlined
            className={`tm-app-top-nav__user-chevron${isMenuOpen ? " is-open" : ""}`}
            aria-hidden="true"
          />
        </button>
      </Dropdown>
    </nav>
  );
}
