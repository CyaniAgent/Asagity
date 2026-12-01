"use client";

import { useEffect } from "react";
import { useI18n } from "@/components/providers/I18nProvider";
import { useToastStore } from "@/stores/toast";

export function ServiceWorkerRegistration() {
  const { t } = useI18n();

  useEffect(() => {
    if (process.env.NODE_ENV !== "production") return;
    if (!("serviceWorker" in navigator)) return;

    let reloaded = false;
    const onControllerChange = () => {
      // The new worker called skipWaiting(), so a stale tab must reload once.
      if (reloaded) return;
      reloaded = true;
      window.location.reload();
    };
    navigator.serviceWorker.addEventListener("controllerchange", onControllerChange);

    navigator.serviceWorker
      .register("/sw.js")
      .then((registration) => {
        registration.onupdatefound = () => {
          const worker = registration.installing;
          if (!worker) return;
          worker.addEventListener("statechange", () => {
            if (worker.state === "installed" && navigator.serviceWorker.controller) {
              useToastStore.getState().addToast({
                icon: "download",
                title: t("pwa.updateTitle"),
                message: t("pwa.updateMessage"),
                duration: 2000,
              });
            }
          });
        };
      })
      .catch(() => {});

    return () => {
      navigator.serviceWorker.removeEventListener("controllerchange", onControllerChange);
    };
  }, [t]);

  return null;
}
