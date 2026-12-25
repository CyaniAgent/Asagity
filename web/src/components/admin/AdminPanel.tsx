"use client";

import { lazy, Suspense, useMemo, useState, type ComponentType } from "react";
import { Text } from "@astryxdesign/core/Text";
import { useI18n } from "@/components/providers/I18nProvider";
import { Icon } from "@/components/ui/Icon";

/**
 * 管理面板（自由窗口）：Android 设置式双栏。
 * 左：按类型均匀分隔的导航（搜索 + 分组标签）；右：当前类型页面。
 * 本面板禁止转为标签页（WindowManager disableTransfer + pageStrip 守卫）。
 * 暂时公开：不做管理员鉴权（开发期），后端接口仍按各自权限返回。
 */

const OverviewPage = lazy(() => import("@/pages/panel/page"));
const UsersPage = lazy(() => import("@/pages/panel/users/page"));
const UserDetailPage = lazy(() => import("@/pages/panel/users/[id]/page"));
const InvitesPage = lazy(() => import("@/pages/panel/invites/page"));
const EmojisPage = lazy(() => import("@/pages/panel/emojis/page"));
const AbusesPage = lazy(() => import("@/pages/panel/abuses/page"));
const ModlogPage = lazy(() => import("@/pages/panel/modlog/page"));
const AnnouncementsPage = lazy(() => import("@/pages/panel/announcements/page"));
const FederationPage = lazy(() => import("@/pages/panel/federation/page"));
const NetPage = lazy(() => import("@/pages/panel/net/page"));
const InstanceSettingsPage = lazy(() => import("@/pages/panel/settings/instance/page"));
const ModerationSettingsPage = lazy(() => import("@/pages/panel/settings/moderation/page"));
const EmailSettingsPage = lazy(() => import("@/pages/panel/settings/email/page"));
const StorageSettingsPage = lazy(() => import("@/pages/panel/settings/storage/page"));
const SecuritySettingsPage = lazy(() => import("@/pages/panel/settings/security/page"));

type Content =
  | { kind: "page"; component: ComponentType<any> }
  | { kind: "placeholder" };

interface AdminItem {
  id: string;
  labelKey: string;
  icon: string;
  content: Content;
}

interface AdminGroup {
  id: string;
  labelKey: string;
  items: AdminItem[];
}

const page = (component: ComponentType<any>): Content => ({ kind: "page", component });
const placeholder: Content = { kind: "placeholder" };

const GROUPS: AdminGroup[] = [
  {
    id: "overview",
    labelKey: "adminPanel.groupsOverview",
    items: [
      { id: "overview", labelKey: "adminPanel.overview", icon: "dashboard", content: page(OverviewPage) },
    ],
  },
  {
    id: "users",
    labelKey: "adminPanel.groupsUsers",
    items: [
      { id: "users", labelKey: "adminPanel.userManagement", icon: "group", content: page(UsersPage) },
      { id: "roles", labelKey: "adminPanel.roles", icon: "verified", content: placeholder },
      { id: "invites", labelKey: "adminPanel.inviteCodes", icon: "person_add", content: page(InvitesPage) },
      { id: "emojis", labelKey: "adminPanel.customEmojis", icon: "tag", content: page(EmojisPage) },
      { id: "avatar-decorations", labelKey: "adminPanel.avatarDecorations", icon: "wand", content: placeholder },
    ],
  },
  {
    id: "content",
    labelKey: "adminPanel.groupsContent",
    items: [
      { id: "abuses", labelKey: "adminPanel.abuseReports", icon: "warning", content: page(AbusesPage) },
      { id: "modlog", labelKey: "adminPanel.modlog", icon: "history", content: page(ModlogPage) },
      { id: "announcements", labelKey: "adminPanel.announcements", icon: "campaign", content: page(AnnouncementsPage) },
      { id: "ads", labelKey: "adminPanel.ads", icon: "star", content: placeholder },
    ],
  },
  {
    id: "federation",
    labelKey: "adminPanel.groupsFederation",
    items: [
      { id: "federation", labelKey: "adminPanel.federation", icon: "globe", content: page(FederationPage) },
      { id: "net", labelKey: "adminPanel.networkTopology", icon: "public", content: page(NetPage) },
      { id: "federation-queue", labelKey: "adminPanel.jobQueue", icon: "sync", content: placeholder },
      { id: "relays", labelKey: "adminPanel.relays", icon: "link", content: placeholder },
    ],
  },
  {
    id: "settings",
    labelKey: "adminPanel.groupsSettings",
    items: [
      { id: "settings-instance", labelKey: "adminPanel.instanceInfo", icon: "info", content: page(InstanceSettingsPage) },
      { id: "settings-moderation", labelKey: "adminPanel.moderationSettings", icon: "shield", content: page(ModerationSettingsPage) },
      { id: "settings-email", labelKey: "adminPanel.emailServer", icon: "mail", content: page(EmailSettingsPage) },
      { id: "settings-storage", labelKey: "adminPanel.objectStorage", icon: "cloud", content: page(StorageSettingsPage) },
      { id: "settings-security", labelKey: "adminPanel.security", icon: "lock", content: page(SecuritySettingsPage) },
      { id: "settings-branding", labelKey: "adminPanel.branding", icon: "palette", content: placeholder },
      { id: "settings-external", labelKey: "adminPanel.externalServices", icon: "link", content: placeholder },
      { id: "settings-webhook", labelKey: "adminPanel.webhook", icon: "sync", content: placeholder },
      { id: "settings-performance", labelKey: "adminPanel.performance", icon: "chart_multiple", content: placeholder },
    ],
  },
  {
    id: "system",
    labelKey: "adminPanel.groupsSystem",
    items: [
      { id: "database", labelKey: "adminPanel.database", icon: "database", content: placeholder },
      { id: "files", labelKey: "adminPanel.files", icon: "folder", content: placeholder },
    ],
  },
];

const ALL_ITEMS = GROUPS.flatMap((g) => g.items.map((item) => ({ ...item, group: g })));

function Fallback() {
  return (
    <div className="flex h-full items-center justify-center py-16">
      <div className="h-6 w-6 animate-spin rounded-full border-2 border-brand border-t-transparent" />
    </div>
  );
}

export function AdminPanelContent() {
  const { t } = useI18n();
  const [selectedId, setSelectedId] = useState("overview");
  const [selectedUserId, setSelectedUserId] = useState<string | null>(null);
  const [query, setQuery] = useState("");

  const visibleGroups = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return GROUPS;
    return GROUPS
      .map((group) => ({
        ...group,
        items: group.items.filter((item) => t(item.labelKey).toLowerCase().includes(q)),
      }))
      .filter((group) => group.items.length > 0);
  }, [query, t]);

  const current = ALL_ITEMS.find((item) => item.id === selectedId) ?? ALL_ITEMS[0];
  const showingUserDetail = selectedUserId != null;

  const renderContent = () => {
    if (showingUserDetail) {
      return (
        <Suspense fallback={<Fallback />}>
          <UserDetailPage userId={selectedUserId} onBack={() => setSelectedUserId(null)} />
        </Suspense>
      );
    }
    if (current.content.kind === "placeholder") {
      return (
        <div className="flex h-full flex-col items-center justify-center gap-3 py-16 text-center">
          <span aria-hidden className="grid size-16 place-items-center rounded-full bg-fg/5">
            <Icon name={current.icon} fontSize={28} className="text-fgdim" />
          </span>
          <Text as="h3" type="label" weight="semibold" display="block">{t(current.labelKey)}</Text>
          <Text as="p" type="supporting" color="secondary">{t("adminPanel.comingSoon")}</Text>
        </div>
      );
    }
    const Page = current.content.component;
    if (current.id === "users") {
      return (
        <Suspense fallback={<Fallback />}>
          <Page onOpenUser={(id: string) => setSelectedUserId(id)} />
        </Suspense>
      );
    }
    return (
      <Suspense fallback={<Fallback />}>
        <Page />
      </Suspense>
    );
  };

  return (
    <div className="flex h-full min-h-0">
      {/* ── 左：类型导航（Android 设置式） ── */}
      <nav
        aria-label={t("adminPanel.title")}
        className="flex w-64 shrink-0 flex-col gap-4 overflow-y-auto overscroll-contain border-r border-line p-4 custom-scrollbar lg:w-72"
        style={{ scrollbarGutter: "stable" }}
      >
        <div className="relative shrink-0">
          <span aria-hidden className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-fgdim">
            <Icon name="search" fontSize={16} />
          </span>
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            type="search"
            aria-label={t("adminPanel.searchPlaceholder")}
            placeholder={t("adminPanel.searchPlaceholder")}
            className="h-10 w-full rounded-full border border-line bg-fg/5 pl-9 pr-3 text-[13px] text-fg placeholder:text-fgdim focus:outline-none focus-visible:ring-2 focus-visible:ring-fgaccent"
          />
        </div>

        {visibleGroups.map((group) => (
          <section key={group.id} aria-label={t(group.labelKey)} className="flex flex-col gap-1">
            <Text as="h3" type="supporting" weight="semibold" color="secondary" display="block" className="px-3 pb-1 tracking-wide">
              {t(group.labelKey)}
            </Text>
            {group.items.map((item) => {
              const active = !showingUserDetail && item.id === selectedId;
              const disabled = item.content.kind === "placeholder";
              return (
                <button
                  key={item.id}
                  type="button"
                  disabled={disabled}
                  aria-current={active ? "page" : undefined}
                  aria-disabled={disabled || undefined}
                  title={disabled ? t("adminPanel.comingSoon") : t(item.labelKey)}
                  onClick={() => { setSelectedId(item.id); setSelectedUserId(null); }}
                  className={`flex w-full items-center gap-3 rounded-xl px-3 py-2 text-left transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
                    active ? "bg-brand/10" : "hover:bg-fg/5"
                  }`}
                >
                  <span
                    aria-hidden
                    className={`grid size-9 shrink-0 place-items-center rounded-lg ${
                      active ? "bg-brand/10 text-fgaccent" : "bg-fg/5 text-fgdim"
                    }`}
                  >
                    <Icon name={item.icon} fontSize={18} />
                  </span>
                  <span className={`min-w-0 flex-1 truncate text-[13px] ${active ? "font-semibold text-fg" : "text-fg"}`}>
                    {t(item.labelKey)}
                  </span>
                  {disabled && (
                    <Text as="span" type="supporting" color="secondary" className="shrink-0 text-[12px]">
                      {t("adminPanel.comingSoon")}
                    </Text>
                  )}
                </button>
              );
            })}
          </section>
        ))}
      </nav>

      {/* ── 右：面包屑 + 当前页面 ── */}
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex shrink-0 items-center gap-2 border-b border-line px-5 py-3">
          <Text as="span" type="supporting" color="secondary">{t("adminPanel.title")}</Text>
          <span aria-hidden className="text-fgdim">/</span>
          <Text as="span" type="supporting">{t(current.group.labelKey)}</Text>
          <span aria-hidden className="text-fgdim">/</span>
          <Text as="span" type="label" weight="semibold">
            {showingUserDetail ? t("adminPanel.userManagement") : t(current.labelKey)}
          </Text>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-5 custom-scrollbar" style={{ scrollbarGutter: "stable" }}>
          {renderContent()}
        </div>
      </div>
    </div>
  );
}
