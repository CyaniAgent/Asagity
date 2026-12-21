"use client";

import { IconButton } from "@astryxdesign/core/IconButton";
import { Popover } from "@astryxdesign/core/Popover";
import { useSystemStore } from "@/stores/system";
import { Icon } from "@/components/ui/Icon";
import { useI18n } from "@/components/providers/I18nProvider";
import { ServiceStatusCard } from "./ServiceStatusCard";

/**
 * 连接状态按钮（视觉不变）：纯图标、无药丸容器。
 * 点击在下方弹出服务状态卡片；dev 态只多一枚 terminal 图标。
 */
export function ConnectionPill() {
  const { t } = useI18n();
  const isBackendOnline = useSystemStore((s) => s.isBackendOnline);
  const isDevMode = useSystemStore((s) => s.isDevMode);
  const label = `${isBackendOnline ? t("header.serverConnected") : t("header.serverDisconnected")}${isDevMode ? ` · ${t("header.inDevelopment")}` : ""}`;

  return (
    <Popover
      label={label}
      placement="below"
      padding={4}
      width={280}
      content={<ServiceStatusCard />}
    >
      <IconButton
        variant="ghost"
        size="lg"
        label={label}
        icon={
          <span className="flex items-center gap-2">
            <Icon
              name={isBackendOnline ? "signal_cellular_alt" : "wifi_off"}
              fontSize={18}
              className={isBackendOnline ? "text-ok" : "text-bad"}
            />
            {isDevMode && <Icon name="terminal" fontSize={16} className="text-fgaccent" />}
          </span>
        }
      />
    </Popover>
  );
}
