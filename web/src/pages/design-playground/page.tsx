"use client";

import { useMemo } from "react";
import { Text } from "@astryxdesign/core/Text";
import { useI18n } from "@/components/providers/I18nProvider";
import { useInstanceStore, DEFAULT_VERSION } from "@/stores/instance";
import { Icon } from "@/components/ui/Icon";

/**
 * Design Playground — 独立的设计决策操场。
 *
 * 不接后端：所有数据均为本地模拟，仅用于预览/讨论赛季 Design System 的视觉语言。
 * 明/暗随主题令牌自动切换；卡片用 <article> 语义，网格按容器宽度自适应。
 */
const PALETTE = [
  { label: "accent", token: "var(--color-accent)" },
  { label: "surface", token: "var(--color-background-surface)" },
  { label: "body", token: "var(--color-background-body)" },
  { label: "fg", token: "var(--color-text-primary)" },
  { label: "success", token: "var(--color-success)" },
  { label: "warning", token: "var(--color-warning)" },
  { label: "error", token: "var(--color-error)" },
  { label: "periwinkle", token: "var(--season-periwinkle)" },
] as const;

interface Category {
  id: string;
  labelKey: string;
  hint: string;
  icon: string;
  preview: React.ReactNode;
}

function Line({ text, className = "" }: { text: string; className?: string }) {
  return <Text as="p" type="supporting" color="secondary" display="block" className={className}>{text}</Text>;
}

function Avatar({ name }: { name: string }) {
  return (
    <span
      aria-hidden
      className="grid h-8 w-8 shrink-0 place-items-center rounded-full bg-fg/10 text-[12px] font-semibold text-fgdim"
    >
      {name.slice(0, 1)}
    </span>
  );
}

export default function DesignPlaygroundPage() {
  const { t } = useI18n();
  const version = useInstanceStore((s) => s.version) || DEFAULT_VERSION;
  const season = useMemo(() => {
    try {
      const cs = getComputedStyle(document.documentElement);
      return (
        cs.getPropertyValue("--season-codename").trim() ||
        "Yukinoshita Glacier"
      );
    } catch {
      return "Yukinoshita Glacier";
    }
  }, []);

  const categories: Category[] = [
    {
      id: "home",
      labelKey: "tabs.home",
      hint: "hero + CTA · 2 actions",
      icon: "home",
      preview: (
        <div className="flex flex-col gap-3">
          <Line text="asagity.io · Ver. 2026.Q4" />
          <div className="flex flex-wrap gap-2">
            <span className="rounded-lg bg-brand px-4 py-2 text-[13px] font-semibold text-onbrand">加入实例</span>
            <span className="rounded-lg border border-line px-4 py-2 text-[13px] font-medium text-fg">已有账户登录</span>
          </div>
        </div>
      ),
    },
    {
      id: "timeline",
      labelKey: "sidebar.timeline",
      hint: "mock notes · 2 items",
      icon: "dynamic_feed",
      preview: (
        <ul className="flex flex-col gap-3">
          {[
            { name: "Yuna", text: "欢迎来到 Design Playground，今天是冰河蓝的一天。" },
            { name: "Miku", text: "主题令牌预览：accent / surface / fg。" },
          ].map((post) => (
            <li key={post.name} className="flex gap-2">
              <Avatar name={post.name} />
              <div className="min-w-0">
                <Text as="p" type="label" weight="medium" display="block">{post.name}</Text>
                <Line text={post.text} className="mt-0.5 break-words" />
              </div>
            </li>
          ))}
        </ul>
      ),
    },
    {
      id: "chat",
      labelKey: "sidebar.chat",
      hint: "mock messages · 2 items",
      icon: "chat",
      preview: (
        <ul className="flex flex-col gap-2">
          <li className="max-w-[85%] rounded-lg bg-fg/5 px-3 py-2 text-[13px] text-fg">今天的设计评审几点？</li>
          <li className="ml-auto max-w-[85%] rounded-lg border border-line px-3 py-2 text-[13px] text-fg">20:00，看新的 Tab 顶栏。</li>
        </ul>
      ),
    },
    {
      id: "topics",
      labelKey: "sidebar.topics",
      hint: "chips · one selected",
      icon: "tag",
      preview: (
        <ul className="flex flex-wrap gap-2">
          {["Asagity", "Gakumasu", "maimai"].map((topic, i) => (
            <li
              key={topic}
              className={`rounded-full border px-3 py-1 text-[12px] ${i === 0 ? "border-brand/40 bg-brand/10 text-fgaccent" : "border-line text-fgdim"}`}
            >
              #{topic}
            </li>
          ))}
        </ul>
      ),
    },
    {
      id: "drive",
      labelKey: "sidebar.skylineDrive",
      hint: "mock files · 3 items",
      icon: "cloud",
      preview: (
        <ul className="flex flex-col divide-y divide-line">
          {[
            { name: "design-tokens.md", size: "20 KB" },
            { name: "theme-preview.png", size: "1.2 MB" },
            { name: "playground.notes", size: "4 KB" },
          ].map((file) => (
            <li key={file.name} className="flex items-center gap-2 py-2">
              <Icon name="description" fontSize={16} className="text-fgdim" />
              <Text as="span" type="supporting" className="min-w-0 flex-1 truncate">{file.name}</Text>
              <Text as="span" type="supporting" color="secondary" className="font-quicksand tabular-nums">{file.size}</Text>
            </li>
          ))}
        </ul>
      ),
    },
    {
      id: "spaces",
      labelKey: "sidebar.clubs",
      hint: "mock groups · 2 items",
      icon: "group",
      preview: (
        <ul className="flex flex-col gap-2">
          {["CyaniAgent", "Glacier Crew"].map((space) => (
            <li key={space} className="flex items-center gap-2 rounded-lg border border-line px-3 py-2">
              <Avatar name={space} />
              <Text as="span" type="label" weight="medium" className="min-w-0 flex-1 truncate">{space}</Text>
              <Text as="span" type="supporting" color="secondary" className="font-quicksand tabular-nums">12</Text>
            </li>
          ))}
        </ul>
      ),
    },
    {
      id: "announcements",
      labelKey: "sidebar.announcements",
      hint: "mock notice · 1 item",
      icon: "campaign",
      preview: (
        <div className="rounded-lg border border-line px-3 py-2">
          <Text as="p" type="label" weight="medium" display="block">2026.Q4 赛季主题已上线</Text>
          <Line text="冰河蓝 × 霜雪中性 × 极光薄荷" className="mt-1" />
        </div>
      ),
    },
    {
      id: "settings",
      labelKey: "sidebar.settings",
      hint: "mock switches · 2 items",
      icon: "settings",
      preview: (
        <dl className="flex flex-col gap-2">
          {["跟随系统深色模式", "减少动效"].map((label, i) => (
            <div key={label} className="flex items-center justify-between gap-3 rounded-lg px-1 py-1">
              <dt><Text as="span" type="supporting">{label}</Text></dt>
              <dd aria-hidden className={`h-4 w-7 shrink-0 rounded-full p-0.5 ${i === 0 ? "bg-brand" : "bg-fg/20"}`}>
                <span className={`block h-3 w-3 rounded-full bg-sheet ${i === 0 ? "translate-x-3" : ""}`} />
              </dd>
            </div>
          ))}
        </dl>
      ),
    },
    {
      id: "system-info",
      labelKey: "welcome.systemInfo",
      hint: "spec rows · Quicksand values",
      icon: "server",
      preview: (
        <dl className="flex flex-col divide-y divide-line">
          {[
            { label: "React", value: "19.3.1" },
            { label: "Go", value: "go1.27.4" },
            { label: ".NET", value: "10.0.14" },
          ].map((row) => (
            <div key={row.label} className="flex items-baseline justify-between gap-3 py-2">
              <dt><Text as="span" type="supporting" color="secondary">{row.label}</Text></dt>
              <dd><Text as="span" type="label" weight="medium" hasTabularNumbers className="font-quicksand">{row.value}</Text></dd>
            </div>
          ))}
        </dl>
      ),
    },
  ];

  return (
    <main className="min-h-dvh w-full overflow-y-auto bg-background-body px-4 pb-10 pt-6 custom-scrollbar" style={{ scrollbarGutter: "stable", overscrollBehavior: "contain" }}>
      <div className="mx-auto flex max-w-6xl flex-col gap-6">
        <header className="rounded-2xl border border-line bg-sheet/90 p-5 shadow-none">
          <Text as="p" type="code" color="secondary" display="block" className="font-mono">
            {t("playground.versionLabel")} · {version}
          </Text>
          <div className="playground-flavor mt-3 rounded-lg px-4 py-4">
            <Text as="h1" type="display-1" weight="semibold" display="block" className="!text-current">{season} Flavor</Text>
            <Text as="p" type="label" display="block" className="mt-2 !text-current">{t("playground.hint")}</Text>
          </div>

          <section aria-label={t("playground.palette")} className="mt-5">
            <Text as="h2" type="label" weight="semibold" display="block" className="text-fg">{t("playground.palette")}</Text>
            <ul className="mt-3 flex flex-wrap gap-2">
              {PALETTE.map((entry) => (
                <li key={entry.label} className="flex items-center gap-2 rounded-lg border border-line px-2 py-1">
                  <span aria-hidden className="h-4 w-4 rounded-sm border border-line" style={{ backgroundColor: entry.token }} />
                  <Text as="span" type="supporting" color="secondary" className="font-mono">{entry.label}</Text>
                </li>
              ))}
            </ul>
          </section>
        </header>

        <section aria-label={t("playground.title")}>
          <ul className="grid gap-4" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(min(100%, 280px), 1fr))" }}>
            {categories.map((category) => (
              <li key={category.id}>
                <article className="flex h-full flex-col gap-3 rounded-2xl border border-line bg-sheet/90 p-4">
                  <hgroup className="flex items-start gap-2">
                    <span aria-hidden className="mt-0.5 text-fgaccent"><Icon name={category.icon} fontSize={18} /></span>
                    <div className="min-w-0">
                      <Text as="h3" type="label" weight="semibold" display="block" className="text-fg">{t(category.labelKey)}</Text>
                      <Text as="p" type="supporting" color="secondary" display="block">{category.hint} · {t("playground.mock")}</Text>
                    </div>
                  </hgroup>
                  <div className="min-w-0 flex-1">{category.preview}</div>
                </article>
              </li>
            ))}
          </ul>
        </section>
      </div>
    </main>
  );
}
