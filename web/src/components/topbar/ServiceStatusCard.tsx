"use client";

import { useState } from "react";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { Text } from "@astryxdesign/core/Text";
import { Icon } from "@/components/ui/Icon";
import { useI18n } from "@/components/providers/I18nProvider";
import { useSystemStore } from "@/stores/system";
import type { ComponentHealthReport } from "@/lib/backend";

type State = "online" | "maintenance" | "offline" | "unknown";

/** 后端契约：maintenance=null（未提供）→ 不臆造维护态；status=degraded → 降级（非维护）。 */
function stateOf(report: ComponentHealthReport | null, probed: boolean): State {
  if (!report) return probed ? "offline" : "unknown";
  if (report.maintenance === true) return "maintenance";
  if (report.status === "ok") return "online";
  if (report.status === "degraded" || report.status === "error") return "offline";
  return "unknown";
}

const VISUAL: Record<State, { icon: string; cls: string; label: string }> = {
  online: { icon: "check_circle", cls: "text-ok", label: "online" },
  maintenance: { icon: "warning", cls: "text-warn", label: "maintenance" },
  offline: { icon: "wifi_off", cls: "text-bad", label: "offline" },
  unknown: { icon: "help_outline", cls: "text-fgdim", label: "unknown" },
};

/**
 * 服务状态内容（design-standard §11）：视觉完全由外层 Popover surface（L2）提供，
 * 这里是 surface 的直接子元素，不再套第二张卡（无 border/background/shadow/padding）。
 */
export function ServiceStatusCard() {
  const { t } = useI18n();
  const engineReport = useSystemStore((s) => s.engineReport);
  const serviceReport = useSystemStore((s) => s.serviceReport);
  const isApiOnline = useSystemStore((s) => s.isApiOnline);
  const isFirstCheck = useSystemStore((s) => s.isFirstCheck);
  const lastCheck = useSystemStore((s) => s.lastHealthCheckAt);
  const check = useSystemStore((s) => s.checkBackendHealth);
  const [checking, setChecking] = useState(false);

  const rows: { name: string; state: State }[] = [
    { name: t("statusCard.core"), state: stateOf(engineReport, !isFirstCheck) },
    { name: t("statusCard.service"), state: stateOf(serviceReport, !isFirstCheck) },
    { name: t("statusCard.api"), state: isFirstCheck ? "unknown" : isApiOnline ? "online" : "offline" },
  ];

  const recheck = async () => {
    if (checking) return;
    setChecking(true);
    try {
      await check();
    } finally {
      setChecking(false);
    }
  };

  return (
    <>
      <Text as="h2" type="label" weight="semibold" display="block" className="text-fg">
        {t("statusCard.title")}
      </Text>
      <dl className="mt-3 flex flex-col gap-2">
        {rows.map((row) => {
          const v = VISUAL[row.state];
          return (
            <div key={row.name} className="flex items-center justify-between gap-3">
              <dt className="flex min-w-0 items-center gap-2">
                <span aria-hidden className={v.cls}><Icon name={v.icon} fontSize={16} /></span>
                <Text as="span" type="label" className="min-w-0 truncate">{row.name}</Text>
              </dt>
              <dd className="shrink-0">
                <Text as="span" type="supporting" className={v.cls}>{t(`statusCard.${v.label}`)}</Text>
              </dd>
            </div>
          );
        })}
      </dl>
      <Divider className="my-3" />
      <footer className="flex items-center justify-between gap-2">
        <Text as="span" type="supporting" color="secondary" className="tabular-nums">
          {t("statusCard.lastCheck")} {lastCheck ? new Date(lastCheck).toLocaleTimeString() : t("statusCard.unknown")}
        </Text>
        <Button
          variant="ghost"
          size="sm"
          label={t("statusCard.recheck")}
          icon={checking ? <Icon name="refresh" fontSize={14} className="animate-spin" /> : <Icon name="refresh" fontSize={14} />}
          isDisabled={checking}
          onClick={() => void recheck()}
        />
      </footer>
      {rows.some((r) => r.state === "unknown") && (
        <Text as="p" type="supporting" color="secondary" display="block" className="mt-2">
          {t("statusCard.maintenanceHint")}
        </Text>
      )}
    </>
  );
}
