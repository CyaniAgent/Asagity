"use client";

import { useState } from "react";
import { IconButton } from "@astryxdesign/core/IconButton";
import { Popover } from "@astryxdesign/core/Popover";
import { Text } from "@astryxdesign/core/Text";
import { ClientLink as Link } from "@/components/ui/ClientLink";
import { useRouter } from "@/hooks/useRouter";
import { useUserStore } from "@/stores/user";
import { Icon } from "@/components/ui/Icon";
import { useI18n } from "@/components/providers/I18nProvider";

/**
 * 用户头像 + 账户菜单。
 *
 * 结构（docs/design/topbar-and-user-menu.md §5）：
 * 身份行 → <hr> → 多用户组（条件渲染）→ 多用户管理（禁用/开发中）→ <hr> → 设置 → 退出。
 * 单用户不显示多用户组；单选账号用 aria-checked，勾选标记由 CSS ::before 渲染。
 */
export function UserAvatar() {
  const { t } = useI18n();
  const router = useRouter();
  const userAvatar = useUserStore((s) => s.avatar);
  const username = useUserStore((s) => s.username);
  const userName = useUserStore((s) => s.user?.name);
  const logout = useUserStore((s) => s.logout);
  const [open, setOpen] = useState(false);

  // 项目当前为单用户模型：多账号列表为空，整组不渲染。
  const accounts: { username: string; name: string; avatar?: string }[] = [];

  /* L3 行内态：仅 alpha tint，无实心底/边框/圆角（design-standard §11） */
  const itemCls =
    "flex w-full items-center gap-3 px-3 py-2 text-left text-fg hover:bg-fg/5 transition-colors disabled:cursor-not-allowed disabled:opacity-50";

  return (
    <Popover
      label={t("userMenu.account")}
      placement="below"
      width={272}
      padding={2}
      isOpen={open}
      onOpenChange={setOpen}
      content={
        <>
          {/* 身份行：链接到个人页 */}
          <Link
            href={username ? `/user/${username}` : "/settings/profile"}
            onClick={() => setOpen(false)}
            className={itemCls}
          >
            {userAvatar ? (
              <img src={userAvatar} alt="" width={32} height={32} className="h-8 w-8 shrink-0 rounded-full object-cover" />
            ) : (
              <span aria-hidden className="grid h-8 w-8 shrink-0 place-items-center rounded-full bg-brand/10">
                <Icon name="person" fontSize={16} className="text-fgaccent" />
              </span>
            )}
            <span className="min-w-0 flex-1">
              <Text as="span" type="label" weight="semibold" display="block" className="truncate">
                {userName || username || t("tabs.home")}
              </Text>
              {username && (
                <Text as="span" type="supporting" color="secondary" display="block" className="truncate">
                  @{username}
                </Text>
              )}
            </span>
          </Link>

          {accounts.length > 0 && (
            <>
              <hr aria-hidden className="my-1 border-line" />
              <div role="group" aria-label={t("userMenu.switchAccount")}>
                {accounts.map((account) => {
                  const active = account.username === username;
                  return (
                    <button
                      key={account.username}
                      type="button"
                      role="menuitemradio"
                      aria-checked={active}
                      onClick={() => setOpen(false)}
                      className={`${itemCls} user-menu-radio`}
                    >
                      {account.avatar ? (
                        <img src={account.avatar} alt="" className="h-6 w-6 shrink-0 rounded-full object-cover" />
                      ) : (
                        <span aria-hidden className="grid h-6 w-6 shrink-0 place-items-center rounded-full bg-fg/10">
                          <Icon name="person" fontSize={12} />
                        </span>
                      )}
                      <Text as="span" type="label" className="min-w-0 flex-1 truncate">{account.name}</Text>
                    </button>
                  );
                })}
              </div>
            </>
          )}

          {/* 多用户管理：结构项常驻，但未实现 → 禁用 + 开发中 */}
          <button
            type="button"
            aria-disabled="true"
            title={t("userMenu.comingSoon")}
            className={`${itemCls} pointer-events-none`}
          >
            <Icon name="user_cog" fontSize={16} className="text-fgdim" />
            <Text as="span" type="label" className="min-w-0 flex-1">{t("userMenu.manageAccounts")}</Text>
            <Text as="span" type="supporting" color="secondary" aria-hidden className="hint text-[11px]">
              {t("userMenu.comingSoon")}
            </Text>
          </button>

          <hr aria-hidden className="my-1 border-line" />

          <Link href="/settings/profile" onClick={() => setOpen(false)} className={itemCls}>
            <Icon name="settings" fontSize={16} className="text-fgdim" />
            <Text as="span" type="label">{t("header.settings")}</Text>
          </Link>
          <button
            type="button"
            onClick={() => { void logout(); setOpen(false); router.replace("/"); }}
            className={`${itemCls} text-bad hover:bg-bad/10`}
          >
            <Icon name="close" fontSize={16} />
            <Text as="span" type="label">{t("header.logout")}</Text>
          </button>
        </>
      }
    >
      <IconButton
        variant="ghost"
        size="lg"
        label={t("userMenu.account")}
        aria-haspopup="menu"
        aria-expanded={open}
        className="size-9 rounded-full ring-2 ring-brand/50 hover:ring-brand"
        icon={userAvatar ? (
          <img src={userAvatar} alt="" width={32} height={32} className="h-8 w-8 rounded-full object-cover" />
        ) : (
          <Icon name="person" fontSize={18} />
        )}
      />
    </Popover>
  );
}
