"use client";

import { useCallback, useEffect, useRef, useState } from "react";

interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed"; platform: string }>;
}

type InstallResult = "success" | "dismissed" | "unsupported" | "error";

/**
 * PWA install capability with a single, progressive-enhancement entry point:
 * navigator.install() first, beforeinstallprompt as fallback.
 * Nothing is shown until the browser confirms that prompting is possible.
 */
export function usePWAInstall() {
  const [supported, setSupported] = useState(false);
  const [installed, setInstalled] = useState(false);
  const deferredPrompt = useRef<BeforeInstallPromptEvent | null>(null);

  useEffect(() => {
    const nav = window.navigator as Navigator & { standalone?: boolean };
    if (
      window.matchMedia("(display-mode: standalone)").matches ||
      nav.standalone === true
    ) {
      setInstalled(true);
    }

    const supportsWebInstall =
      typeof (Navigator.prototype as Navigator & { install?: unknown }).install ===
      "function";
    if (supportsWebInstall) setSupported(true);

    const onBeforeInstallPrompt = (event: Event) => {
      event.preventDefault();
      deferredPrompt.current = event as BeforeInstallPromptEvent;
      if (!supportsWebInstall) setSupported(true);
    };

    const onAppInstalled = () => {
      setInstalled(true);
      setSupported(false);
      deferredPrompt.current = null;
    };

    window.addEventListener("beforeinstallprompt", onBeforeInstallPrompt);
    window.addEventListener("appinstalled", onAppInstalled);
    return () => {
      window.removeEventListener("beforeinstallprompt", onBeforeInstallPrompt);
      window.removeEventListener("appinstalled", onAppInstalled);
    };
  }, []);

  const install = useCallback(async (): Promise<InstallResult> => {
    const nav = navigator as Navigator & { install?: () => Promise<void> };
    try {
      // Call synchronously inside the click handler so transient user
      // activation is preserved.
      if (typeof nav.install === "function") {
        await nav.install();
        return "success";
      }

      const prompt = deferredPrompt.current;
      if (prompt) {
        // The event is single-use; clear it before awaiting the choice.
        deferredPrompt.current = null;
        await prompt.prompt();
        const { outcome } = await prompt.userChoice;
        return outcome === "accepted" ? "success" : "dismissed";
      }

      return "unsupported";
    } catch (error) {
      if (error instanceof Error && error.name === "AbortError") {
        return "dismissed";
      }
      console.error("[PWA] install failed", error);
      return "error";
    }
  }, []);

  return { supported, installed, install };
}
