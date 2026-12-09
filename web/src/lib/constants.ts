/** Yukinoshita Glacier accent — glacier.light[60], see docs/design-tokens.md §2 */
export const GLACIER_ACCENT = "#2E76B8";

export const ERROR_CODES = {
  INIT_FAILED: "INIT_FAILED",
  NETWORK_TIMEOUT: "NETWORK_TIMEOUT",
  CONNECTION_FAILED: "CONNECTION_FAILED",
  UNKNOWN: "UNKNOWN",
} as const;

export const STORAGE_KEYS = {
  ACCESS_TOKEN: "asagity_access_token",
  REFRESH_TOKEN: "asagity_refresh_token",
  USER_PROFILE: "asagity_user_profile",
  COLOR_MODE: "asagity-color-mode",
  DEV_MODE: "asgt_dev_mode_forever",
  TIMELINE_CACHE: "asgt_timeline_cache",
} as const;

export const ROUTES = {
  HOME: "/",
  LOGIN: "/login",
  REGISTER: "/register",
  ABOUT: "/about",
  DRIVE: "/drive",
  DRIVE_DROP: "/drive/drop",
  SETTINGS: "/settings",
  SETTINGS_PROFILE: "/settings/profile",
  SETTINGS_PERSONALIZATION: "/settings/personalization",
  TOPIC: "/topic",
  TOPIC_CREATE: "/topic/create",
  CHAT: "/chat",
  CHAT_CONTACTS: "/chat/contacts",
  PANEL: "/panel",
  PANEL_SETTINGS: "/panel/settings",
  PANEL_ABOUT: "/panel/about",
  POST_DETAIL: "/post",
  BOOKMARKS: "/bookmarks",
  ANNOUNCEMENT: "/announcement",
  ORGS: "/orgs",
  MORE: "/more",
  DEVELOPER: "/developer",
} as const;

export const PUBLIC_PAGES = ["/", "/login", "/register", "/about", "/design-playground"];

export const OFFLINE_ALLOWED_PATHS = ["/", "/settings", "/about"];
