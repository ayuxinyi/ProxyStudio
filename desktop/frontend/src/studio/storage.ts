import type { CaCertConfig } from './types';

const PREFIX = 'ps-studio:';

export function loadStudioJson<T>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(PREFIX + key);
    if (!raw) return fallback;
    const parsed = JSON.parse(raw) as T;
    return parsed ?? fallback;
  } catch {
    return fallback;
  }
}

export function saveStudioJson<T>(key: string, value: T): void {
  try {
    localStorage.setItem(PREFIX + key, JSON.stringify(value));
  } catch {
    // Ignore storage quota or sandboxed WebView restrictions; session state stays active.
  }
}


export function loadCaConfig(fallback: CaCertConfig): CaCertConfig {
  const loaded = loadStudioJson<Partial<CaCertConfig>>('ca-config', fallback);
  const { proxyAuthUser: _storedUser, proxyAuthPass: _storedPass, ...persisted } = loaded;
  saveStudioJson('ca-config', persisted);
  return { ...fallback, ...persisted, proxyAuthUser: '', proxyAuthPass: '' };
}

export function saveCaConfig(config: CaCertConfig): void {
  const { proxyAuthUser: _user, proxyAuthPass: _pass, ...safeConfig } = config;
  saveStudioJson('ca-config', safeConfig);
}
