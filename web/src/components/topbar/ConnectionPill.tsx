"use client";

import { useSystemStore } from "@/stores/system";
import { Icon } from "@/components/ui/Icon";
import { useI18n } from "@/components/providers/I18nProvider";

/**
 * 连接状态：信息型纯图标（role=img + aria-label），不可点击。
 * dev 态只多一枚 terminal 图标，不再有药丸容器与「开发中」文字。
 */
export function ConnectionPill() {
  const { t } = useI18n();
  const isBackendOnline = useSystemStore((s) => s.isBackendOnline);
  const isDevMode = useSystemStore((s) => s.isDevMode);
  const label = `${isBackendOnline ? t("header.serverConnected") : t("header.serverDisconnected")}${isDevMode ? ` · ${t("header.inDevelopment")}` : ""}`;

  return (
    <span className="flex items-center gap-2 shrink-0" role="img" aria-label={label} title={label}>
      <Icon
        name={isBackendOnline ? "signal_cellular_alt" : "wifi_off"}
        fontSize={18}
        className={isBackendOnline ? "text-ok" : "text-bad"}
      />
      {isDevMode && <Icon name="terminal" fontSize={16} className="text-fgaccent" />}
    </span>
  );
}
