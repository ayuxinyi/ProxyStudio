export type StudioView =
  | 'overview'
  | 'network'
  | 'toolchain'
  | 'apps'
  | 'bypass'
  | 'diagnostics'
  | 'snapshots';

export type ThemeMode = 'dark' | 'light';
export type ShellFlavor = 'posix' | 'fish' | 'pwsh' | 'px';
export type DiagTab = 'traffic' | 'doctor' | 'guide';
export type ToolSectionTab = 'global' | 'workspace' | 'ca';

export interface PresetEndpoint {
  name: string;
  http: string;
  socks: string;
  badge: string;
}

export interface ToolRecipeMeta {
  id: string;
  backendScope?: 'windows' | 'system' | 'git' | 'npm' | 'environment';
  name: string;
  subtitle: string;
  configPathMac: string;
  configPathWin: string;
  tone: 'blue' | 'orange' | 'indigo' | 'teal' | 'green' | 'purple' | 'cyan' | 'slate';
  icon: string;
  verifyCmdMac: string;
  verifyCmdWin: string;
}

export interface BypassGroup {
  id: string;
  name: string;
  description: string;
  tone: 'blue' | 'teal' | 'indigo' | 'green';
  enabled: boolean;
  rules: string[];
}

export interface CaCertConfig {
  enabled: boolean;
  preset: 'proxyman' | 'mitmproxy' | 'charles' | 'custom';
  certPath: string;
  injectNode: boolean;
  injectPython: boolean;
  injectGitCargo: boolean;
  proxyAuthUser: string;
  proxyAuthPass: string;
}

export interface WorkspaceProfile {
  id: string;
  name: string;
  path: string;
  gitLocal: boolean;
  npmLocal: boolean;
  cargoLocal: boolean;
  dotenvLocal: boolean;
  note: string;
}

export interface TroubleshootGuideItem {
  id: string;
  category: 'terminal' | 'ai-apps' | 'macos' | 'git' | 'network';
  title: string;
  summary: string;
  bullets: string[];
  quickCmd?: string;
}

export interface RouteSimulationResult {
  host: string;
  matchedGroup?: string;
  matchedRule?: string;
  direct: boolean;
  reason: string;
}
