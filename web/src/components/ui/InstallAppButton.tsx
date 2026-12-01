"use client";

import { Button } from "@astryxdesign/core/Button";
import { Icon } from "@/components/ui/Icon";
import { useI18n } from "@/components/providers/I18nProvider";
import { usePWAInstall } from "@/hooks/usePWAInstall";
import { useToastStore } from "@/stores/toast";

export interface InstallAppButtonProps {
  /** Stretch the button to the width of its container. */
  fullWidth?: boolean;
}

/**
 * Install affordance that only appears when the browser actually supports
 * installing this app. Falls back to the browser's own install UI otherwise.
 */
export function InstallAppButton({ fullWidth = false }: InstallAppButtonProps) {
  const { t } = useI18n();
  const { supported, installed, install } = usePWAInstall();
  const addToast = useToastStore((s) => s.addToast);

  if (installed || !supported) return null;

  const handleInstall = async () => {
    const result = await install();
    if (result === "error") {
      addToast({
        icon: "error",
        title: t("pwa.install"),
        message: t("pwa.installFailed"),
      });
    }
  };

  return (
    <Button
      label={t("pwa.install")}
      variant="secondary"
      size="md"
      width={fullWidth ? "100%" : undefined}
      icon={<Icon name="download" fontSize={18} />}
      clickAction={handleInstall}
    />
  );
}
