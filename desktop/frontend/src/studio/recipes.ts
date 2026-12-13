import type { ScopeState, Settings } from '../api';
import { TOOL_RECIPES } from './catalog';
import type {
  BypassGroup,
  CaCertConfig,
  RouteSimulationResult,
  ShellFlavor,
  WorkspaceProfile,
} from './types';

function quotePosix(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`;
}

function quotePwsh(value: string): string {
  return `'${value.replace(/'/g, "''")}'`;
}

export function formatProxyEndpoints(settings: Settings, ca?: CaCertConfig): {
  httpUrl: string;
  socksUrl: string;
  hostPortHttp: string;
  hostPortSocks: string;
} {
  const hostPortHttp = (settings.http || '127.0.0.1:7897').trim();
  const hostPortSocks = (settings.socks || '').trim();
  const hasAuth = !!(ca?.enabled && ca.proxyAuthUser.trim());
  const authPrefix = hasAuth
    ? `${encodeURIComponent(ca!.proxyAuthUser.trim())}:${encodeURIComponent(ca!.proxyAuthPass)}@`
    : '';
  const httpUrl = `http://${authPrefix}${hostPortHttp}`;
  const socksUrl = hostPortSocks ? `socks5://${authPrefix}${hostPortSocks}` : httpUrl;
  return { httpUrl, socksUrl, hostPortHttp, hostPortSocks };
}

export function flattenBypassRules(groups: BypassGroup[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const g of groups) {
    if (!g.enabled) continue;
    for (const raw of g.rules) {
      const r = raw.trim();
      if (r && !seen.has(r)) {
        seen.add(r);
        out.push(r);
      }
    }
  }
  return out.length ? out : ['localhost', '127.0.0.1', '::1'];
}

export function buildCaEnvPairs(ca?: CaCertConfig): Array<[string, string]> {
  if (!ca?.enabled || !ca.certPath.trim()) return [];
  const p = ca.certPath.trim();
  const pairs: Array<[string, string]> = [];
  if (ca.injectNode) {
    pairs.push(['NODE_EXTRA_CA_CERTS', p], ['NODE_USE_ENV_PROXY', '1']);
  }
  if (ca.injectPython) {
    pairs.push(['SSL_CERT_FILE', p], ['REQUESTS_CA_BUNDLE', p], ['PIP_CERT', p]);
  }
  if (ca.injectGitCargo) {
    pairs.push(['GIT_SSL_CAINFO', p], ['CARGO_HTTP_CAINFO', p]);
  }
  return pairs;
}

export function buildShellSnippet(
  flavor: ShellFlavor,
  settings: Settings,
  groups: BypassGroup[],
  ca?: CaCertConfig,
  backendBaseCommand?: string,
): string {
  const { httpUrl, socksUrl } = formatProxyEndpoints(settings, ca);
  const noProxy = flattenBypassRules(groups).join(',');
  const caPairs = buildCaEnvPairs(ca);

  if (flavor === 'posix') {
    const lines: string[] = [];
    if (backendBaseCommand && !ca?.enabled && groups.every(g => g.id === 'lan' || !g.enabled)) {
      lines.push(backendBaseCommand);
    } else {
      lines.push(
        `export HTTP_PROXY=${quotePosix(httpUrl)} HTTPS_PROXY=${quotePosix(httpUrl)} ALL_PROXY=${quotePosix(socksUrl)}`,
        'export http_proxy="$HTTP_PROXY" https_proxy="$HTTPS_PROXY" all_proxy="$ALL_PROXY"',
        `export NO_PROXY=${quotePosix(noProxy)}`,
        'export no_proxy="$NO_PROXY"',
      );
    }
    if (caPairs.length) {
      lines.push(
        '# 自签名 CA 证书信任链注入',
        `export ${caPairs.map(([k, v]) => `${k}=${quotePosix(v)}`).join(' ')}`,
      );
    }
    return lines.join('\n');
  }

  if (flavor === 'fish') {
    const lines = [
      `set -gx HTTP_PROXY ${quotePosix(httpUrl)}; set -gx HTTPS_PROXY ${quotePosix(httpUrl)}; set -gx ALL_PROXY ${quotePosix(socksUrl)}`,
      'set -gx http_proxy $HTTP_PROXY; set -gx https_proxy $HTTPS_PROXY; set -gx all_proxy $ALL_PROXY',
      `set -gx NO_PROXY ${quotePosix(noProxy)}; set -gx no_proxy $NO_PROXY`,
    ];
    for (const [k, v] of caPairs) {
      lines.push(`set -gx ${k} ${quotePosix(v)}`);
    }
    return lines.join('\n');
  }

  if (flavor === 'pwsh') {
    const parts = [
      `$env:HTTP_PROXY=${quotePwsh(httpUrl)}`,
      `$env:HTTPS_PROXY=${quotePwsh(httpUrl)}`,
      `$env:ALL_PROXY=${quotePwsh(socksUrl)}`,
      `$env:NO_PROXY=${quotePwsh(noProxy)}`,
    ];
    for (const [k, v] of caPairs) {
      parts.push(`$env:${k}=${quotePwsh(v)}`);
    }
    return parts.join('; ');
  }

  // flavor === 'px'
  const extraExports = caPairs.length
    ? ` ${caPairs.map(([k, v]) => `${k}=${quotePosix(v)}`).join(' ')}`
    : '';
  return [
    '# 写入 ~/.zshrc 后即可按需单次挂代理执行任意命令:',
    `px() { HTTP_PROXY=${quotePosix(httpUrl)} HTTPS_PROXY=${quotePosix(httpUrl)} ALL_PROXY=${quotePosix(socksUrl)} NO_PROXY=${quotePosix(noProxy)}${extraExports} "$@"; }`,
    '# 用法示例: px git clone https://github.com/org/repo.git',
  ].join('\n');
}

export function buildCaVerifyCommand(ca: CaCertConfig, settings: Settings, isMac: boolean): string {
  const cert = ca.certPath.trim() || '~/.proxyman/proxyman-ca.pem';
  const proxy = (settings.http || '127.0.0.1:7897').trim();
  return isMac
    ? `curl -I --proxy http://${proxy} --cacert ${quotePosix(cert)} https://www.gstatic.com/generate_204`
    : `curl.exe -I -x http://${proxy} --cacert "${cert}" https://www.gstatic.com/generate_204`;
}

export function buildToolConfigSnippet(
  toolId: string,
  tab: 'config' | 'verify',
  settings: Settings,
  options: {
    isMac: boolean;
    gitDomainScoped: boolean;
    bypassGroups: BypassGroup[];
    ca?: CaCertConfig;
    liveScope?: ScopeState;
  },
): string {
  const meta = TOOL_RECIPES.find(t => t.id === toolId) ?? TOOL_RECIPES[0];
  if (tab === 'verify') {
    return `# 单击此代码块即刻复制终端验证命令\n${options.isMac ? meta.verifyCmdMac : meta.verifyCmdWin}`;
  }

  const { httpUrl, socksUrl, hostPortHttp, hostPortSocks } = formatProxyEndpoints(settings, options.ca);
  const bypass = flattenBypassRules(options.bypassGroups);
  const socksTarget = hostPortSocks || hostPortHttp;
  const caCert = options.ca?.enabled && options.ca.certPath.trim() ? options.ca.certPath.trim() : '';

  // Surface actual live readback values when available from native backend.
  const liveEntries = options.liveScope?.readable && options.liveScope.values
    ? Object.entries(options.liveScope.values)
        .filter(([, v]) => v.exists && v.items?.length)
        .map(([k, v]) => `# 实时回读 ${k} = ${v.items!.join(', ')}`)
    : [];
  const liveHeader = liveEntries.length ? `${liveEntries.join('\n')}\n\n` : '';

  switch (toolId) {
    case 'system':
      return options.isMac
        ? `${liveHeader}# macOS NetworkService 手动代理写入预览\nHTTPEnable = 1 (${hostPortHttp})\nHTTPSEnable = 1 (${hostPortHttp})\n${hostPortSocks ? `SOCKSEnable = 1 (${hostPortSocks})\n` : ''}ExceptionsList = (${bypass.slice(0, 8).join(', ')})`
        : `${liveHeader}# Windows Internet Settings 注册表配置\nProxyEnable = 1\nProxyServer = http=${hostPortHttp};https=${hostPortHttp}${hostPortSocks ? `;socks=${hostPortSocks}` : ''}\nProxyOverride = ${bypass.slice(0, 8).join(';')};<local>`;

    case 'git':
      if (options.gitDomainScoped) {
        return `${liveHeader}# ~/.gitconfig (按海外代码托管域名精准分流 · 内网 GitLab 保持直连)\n[http "https://github.com"]\n\tproxy = ${httpUrl}\n[http "https://gist.github.com"]\n\tproxy = ${httpUrl}\n[http "https://gitlab.com"]\n\tproxy = ${httpUrl}\n[http "https://huggingface.co"]\n\tproxy = ${httpUrl}${caCert && options.ca?.injectGitCargo ? `\n[http]\n\tsslCAInfo = ${caCert}` : ''}`;
      }
      return `${liveHeader}# ~/.gitconfig (全局 HTTPS 代理)\n[http]\n\tproxy = ${httpUrl}${caCert && options.ca?.injectGitCargo ? `\n\tsslCAInfo = ${caCert}` : ''}\n[https]\n\tproxy = ${httpUrl}`;

    case 'npm':
      return `${liveHeader}# ~/.npmrc (保留原有 registry 与认证 token)\nproxy=${httpUrl}/\nhttps-proxy=${httpUrl}/\nnoproxy=${bypass.slice(0, 6).join(',')}${caCert && options.ca?.injectNode ? `\ncafile=${caCert}` : ''}`;

    case 'environment':
      return buildShellSnippet(options.isMac ? 'posix' : 'pwsh', settings, options.bypassGroups, options.ca);

    case 'git-ssh':
      return options.isMac
        ? `# ~/.ssh/config (443 端口穿透，解决 ssh: connect to host github.com port 22 超时)\nHost github.com ssh.github.com\n  HostName ssh.github.com\n  Port 443\n  User git\n  ProxyCommand nc -X ${hostPortSocks ? '5' : 'connect'} -x ${socksTarget} %h %p`
        : `# %USERPROFILE%\\.ssh\\config (需使用 Git for Windows 自带 connect.exe)\nHost github.com ssh.github.com\n  HostName ssh.github.com\n  Port 443\n  User git\n  ProxyCommand connect -${hostPortSocks ? 'S' : 'H'} ${socksTarget} %h %p`;

    case 'cargo':
      return `# ~/.cargo/config.toml\n[http]\nproxy = "${httpUrl}"\nmultiplexing = true\ntimeout = 60${caCert && options.ca?.injectGitCargo ? `\ncainfo = "${caCert}"` : ''}`;

    case 'pip':
      return `# pip.conf / uv 代理配置\n[global]\nproxy = ${httpUrl}${caCert && options.ca?.injectPython ? `\ncert = ${caCert}` : ''}\n\n# uv 环境变量配套:\n# UV_HTTP_PROXY=${httpUrl}`;

    case 'go': {
      const corpRules = options.bypassGroups
        .filter(g => g.enabled && (g.id === 'corp' || g.id === 'dev'))
        .flatMap(g => g.rules)
        .join(',');
      return `# Go Modules 代理与私有仓库直连绕过\nGOPROXY=https://proxy.golang.org,direct\nGONOPROXY=${corpRules || '*.corp.internal,gitlab.company.cn'}\nGONOSUMDB=${corpRules || '*.corp.internal,gitlab.company.cn'}\nHTTPS_PROXY=${httpUrl}`;
    }

    case 'docker':
      return `// ~/.docker/config.json\n{\n  "proxies": {\n    "default": {\n      "httpProxy": "${httpUrl}",\n      "httpsProxy": "${httpUrl}",\n      "noProxy": "${bypass.slice(0, 8).join(',')}"\n    }\n  }\n}`;

    case 'px-hook':
    default:
      return buildShellSnippet('px', settings, options.bypassGroups, options.ca);
  }
}

export function buildWorkspaceCommands(
  ws: WorkspaceProfile,
  mode: 'apply' | 'clean',
  settings: Settings,
  isMac: boolean,
  ca?: CaCertConfig,
): string {
  const dir = ws.path.trim() || '~/Projects/my-repo';
  const { httpUrl, socksUrl } = formatProxyEndpoints(settings, ca);
  const caCert = ca?.enabled && ca.certPath.trim() ? ca.certPath.trim() : '';
  const marker = '# Managed by ProxyStudio. This file may be removed by ProxyStudio.';
  for (const [label, value] of [['HTTP proxy', httpUrl], ['SOCKS proxy', socksUrl], ['CA certificate path', caCert]] as const) {
    if (/[\r\n\0]/.test(value)) throw new Error(label + ' must be a single line');
  }
  const files = [...(ws.cargoLocal ? ['.cargo/config.toml'] : []), ...(ws.dotenvLocal ? ['.env.proxy.local'] : [])];

  if (!isMac) {
    const lines = [
      "$ErrorActionPreference = 'Stop'",
      '$workspaceDir = ' + quotePwsh(dir),
      "if (-not (Test-Path -LiteralPath $workspaceDir -PathType Container)) { throw 'Project directory does not exist' }",
      'Set-Location -LiteralPath $workspaceDir',
      '$script:proxyStudioMarker = ' + quotePwsh(marker),
      'function Assert-ProxyStudioFile {',
      '  param([string]$Path)',
      '  if (-not (Test-Path -LiteralPath $Path)) { return }',
      '  $item = Get-Item -LiteralPath $Path -Force',
      '  if ($item.PSIsContainer -or (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0)) { throw "Refusing to modify a non-regular file: $Path" }',
      '  if (-not (Select-String -LiteralPath $Path -SimpleMatch -Quiet -Pattern $script:proxyStudioMarker)) { throw "Refusing to modify an unowned file: $Path" }',
      '}',
    ];
    if (ws.cargoLocal) lines.push(
      'if (Test-Path -LiteralPath .cargo) { $item = Get-Item -LiteralPath .cargo -Force; if (-not $item.PSIsContainer -or (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0)) { throw "Refusing to use an unsafe .cargo path" } }',
    );
    for (const file of files) lines.push('Assert-ProxyStudioFile -Path ' + quotePwsh(file));

    if (mode === 'clean') {
      lines.push('# 在项目目录清理由 ProxyStudio 创建的局部代理配置');
      if (ws.gitLocal) {
        for (const key of ['http.proxy', 'https.proxy', 'http.sslCAInfo']) {
          lines.push(
            'git config --local --unset-all ' + key + ' 2>$null',
            "if ($LASTEXITCODE -ne 0 -and $LASTEXITCODE -ne 5) { throw 'git cleanup failed: " + key + "' }",
          );
        }
      }
      if (ws.npmLocal) lines.push(
        'npm config delete proxy --location=project',
        "if ($LASTEXITCODE -ne 0) { throw 'npm proxy cleanup failed' }",
        'npm config delete https-proxy --location=project',
        "if ($LASTEXITCODE -ne 0) { throw 'npm proxy cleanup failed' }",
      );
      for (const file of files) lines.push('if (Test-Path -LiteralPath ' + quotePwsh(file) + ') { Remove-Item -LiteralPath ' + quotePwsh(file) + ' -Force }');
      return lines.join('\n');
    }

    lines.push('# 仅对项目目录注入局部代理配置');
    if (ws.gitLocal) {
      lines.push(
        'git config --local http.proxy ' + quotePwsh(httpUrl),
        "if ($LASTEXITCODE -ne 0) { throw 'git proxy setup failed' }",
        'git config --local https.proxy ' + quotePwsh(httpUrl),
        "if ($LASTEXITCODE -ne 0) { throw 'git proxy setup failed' }",
      );
      if (caCert && ca?.injectGitCargo) lines.push(
        'git config --local http.sslCAInfo ' + quotePwsh(caCert),
        "if ($LASTEXITCODE -ne 0) { throw 'git CA setup failed' }",
      );
    }
    if (ws.npmLocal) lines.push(
      'npm config set proxy ' + quotePwsh(httpUrl) + ' --location=project',
      "if ($LASTEXITCODE -ne 0) { throw 'npm proxy setup failed' }",
      'npm config set https-proxy ' + quotePwsh(httpUrl) + ' --location=project',
      "if ($LASTEXITCODE -ne 0) { throw 'npm proxy setup failed' }",
    );
    if (ws.cargoLocal || ws.dotenvLocal) lines.push(
      'function Write-ProxyStudioFile {',
      '  param([string]$Path, [string[]]$Content)',
      '  $Path = Join-Path -Path (Get-Location).Path -ChildPath $Path',
      '  $parent = Split-Path -Parent $Path',
      '  if (-not (Test-Path -LiteralPath $parent -PathType Container)) { New-Item -ItemType Directory -Path $parent | Out-Null }',
      '  $temp = Join-Path $parent ((Split-Path -Leaf $Path) + ".proxystudio." + [Guid]::NewGuid().ToString("N"))',
      '  try {',
      '    [IO.File]::WriteAllText($temp, (($Content -join [Environment]::NewLine) + [Environment]::NewLine), [Text.UTF8Encoding]::new($false))',
      '    if (Test-Path -LiteralPath $Path) { Assert-ProxyStudioFile -Path $Path; [IO.File]::Replace($temp, (Resolve-Path -LiteralPath $Path).Path, $null) } else { [IO.File]::Move($temp, [IO.Path]::GetFullPath($Path)) }',
      '  } finally { if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp -Force } }',
      '}',
    );
    if (ws.cargoLocal) lines.push(
      'Write-ProxyStudioFile -Path ' + quotePwsh('.cargo/config.toml') + ' -Content @(' +
        [marker, '[http]', 'proxy = ' + JSON.stringify(httpUrl), 'multiplexing = true'].map(quotePwsh).join(', ') + ')',
    );
    if (ws.dotenvLocal) {
      const envLines = [marker, 'HTTP_PROXY=' + httpUrl, 'HTTPS_PROXY=' + httpUrl, 'ALL_PROXY=' + socksUrl];
      if (caCert) envLines.push('NODE_EXTRA_CA_CERTS=' + caCert, 'SSL_CERT_FILE=' + caCert);
      lines.push('Write-ProxyStudioFile -Path ' + quotePwsh('.env.proxy.local') + ' -Content @(' + envLines.map(quotePwsh).join(', ') + ')');
    }
    return lines.join('\n');
  }

  const shellDir = dir === '~' ? '"$HOME"' : dir.startsWith('~/') ? '"$HOME"/' + quotePosix(dir.slice(2)) : quotePosix(dir);
  const lines = [
    'set -eu',
    'workspace_dir=' + shellDir,
    "if [ ! -d \"$workspace_dir\" ]; then printf '%s\\n' 'Project directory does not exist' >&2; exit 1; fi",
    'cd -- "$workspace_dir" || exit 1',
  ];
  if (ws.cargoLocal) lines.push(
    "if [ -L '.cargo' ] || { [ -e '.cargo' ] && [ ! -d '.cargo' ]; }; then printf '%s\\n' 'Refusing to use an unsafe .cargo path' >&2; exit 1; fi",
  );
  for (const file of files) {
    const quoted = quotePosix(file);
    lines.push(
      'if [ -L ' + quoted + ' ] || { [ -e ' + quoted + ' ] && { [ ! -f ' + quoted + ' ] || ! grep -Fqx ' + quotePosix(marker) + ' ' + quoted + '; }; }; then printf \'%s\\n\' ' +
        quotePosix('Refusing to modify an unowned or non-regular file: ' + file) + ' >&2; exit 1; fi',
    );
  }

  if (mode === 'clean') {
    lines.push('# 清理项目目录中由 ProxyStudio 创建的局部代理配置');
    if (ws.gitLocal) lines.push(
      'git config --local --unset-all http.proxy || true',
      'git config --local --unset-all https.proxy || true',
      'git config --local --unset-all http.sslCAInfo || true',
    );
    if (ws.npmLocal) lines.push('npm config delete proxy --location=project || true', 'npm config delete https-proxy --location=project || true');
    for (const file of files) lines.push('if [ -e ' + quotePosix(file) + ' ]; then rm -f ' + quotePosix(file) + '; fi');
    return lines.join('\n');
  }

  lines.push('# 仅对项目目录注入局部代理配置');
  if (ws.gitLocal) {
    lines.push('git config --local http.proxy ' + quotePosix(httpUrl), 'git config --local https.proxy ' + quotePosix(httpUrl));
    if (caCert && ca?.injectGitCargo) lines.push('git config --local http.sslCAInfo ' + quotePosix(caCert));
  }
  if (ws.npmLocal) lines.push(
    'npm config set proxy ' + quotePosix(httpUrl) + ' --location=project',
    'npm config set https-proxy ' + quotePosix(httpUrl) + ' --location=project',
    ...(caCert && ca?.injectNode ? ['npm config set cafile ' + quotePosix(caCert) + ' --location=project'] : []),
  );
  const writeManagedFile = (path: string, content: string[]) => {
    const parent = path.includes('/') ? path.slice(0, path.lastIndexOf('/') + 1) : '';
    const leaf = path.slice(path.lastIndexOf('/') + 1);
    return [
      'tmp=$(mktemp ' + quotePosix(parent + '.' + leaf + '.proxystudio.XXXXXX') + ')',
      'trap \'rm -f "$tmp"\' 0 HUP INT TERM',
      'printf \'%s\\n\' ' + content.map(quotePosix).join(' ') + ' > "$tmp"',
      'mv -f "$tmp" ' + quotePosix(path),
      'trap - 0 HUP INT TERM',
    ];
  };
  if (ws.cargoLocal) {
    lines.push('mkdir -p .cargo');
    lines.push(...writeManagedFile('.cargo/config.toml', [marker, '[http]', 'proxy = ' + JSON.stringify(httpUrl), 'multiplexing = true']));
  }
  if (ws.dotenvLocal) {
    const envLines = [marker, 'HTTP_PROXY=' + httpUrl, 'HTTPS_PROXY=' + httpUrl, 'ALL_PROXY=' + socksUrl];
    if (caCert) envLines.push('NODE_EXTRA_CA_CERTS=' + caCert, 'SSL_CERT_FILE=' + caCert);
    lines.push(...writeManagedFile('.env.proxy.local', envLines));
  }
  return lines.join('\n');
}
function ipInCidr(host: string, cidr: string): boolean {
  const parseIpv4 = (address: string): bigint | undefined => {
    const octets = address.split('.');
    if (octets.length !== 4 || octets.some(part => !/^(0|[1-9]\d{0,2})$/.test(part) || Number(part) > 255)) return undefined;
    return octets.reduce((value, part) => (value << 8n) | BigInt(part), 0n);
  };
  const [networkPart, prefixPart, ...extra] = cidr.split('/');
  if (extra.length || !/^(0|[1-9]\d?)$/.test(prefixPart ?? '')) return false;
  const address = parseIpv4(host);
  const network = parseIpv4(networkPart ?? '');
  const prefix = Number(prefixPart);
  if (address === undefined || network === undefined || prefix > 32) return false;
  const mask = prefix === 0 ? 0n : (0xffff_ffffn << BigInt(32 - prefix)) & 0xffff_ffffn;
  return (address & mask) === (network & mask);
}
export function extractHostFromInput(raw: string): string {
  const trimmed = (raw || '').trim();
  if (!trimmed) return '';
  // Support SSH scp-like syntax: git@gitlab.company.cn:group/repo.git
  const sshMatch = trimmed.match(/^[^@/\s]+@([^:/\s]+):/);
  if (sshMatch) return sshMatch[1].toLowerCase();
  try {
    const u = new URL(trimmed.includes('://') ? trimmed : `https://${trimmed}`);
    return u.hostname.replace(/^\[|\]$/g, '').toLowerCase();
  } catch {
    return trimmed.split('/')[0].split(':')[0].toLowerCase();
  }
}

export function simulateBypassRoute(
  rawInput: string,
  groups: BypassGroup[],
  proxyEnabled: boolean,
  httpEndpoint: string,
): RouteSimulationResult {
  const host = extractHostFromInput(rawInput);
  if (!host) {
    return { host: '—', direct: true, reason: '请输入目标 URL、域名或 IP' };
  }

  for (const group of groups) {
    if (!group.enabled) continue;
    for (const rawRule of group.rules) {
      const rule = rawRule.trim().toLowerCase();
      if (!rule) continue;
      if (rule === host) {
        return { host, matchedGroup: group.name, matchedRule: rawRule, direct: true, reason: `命中直连规则 ${rawRule}` };
      }
      if (rule.startsWith('*.')) {
        const suffix = rule.slice(1); // .corp.internal
        const root = rule.slice(2); // corp.internal
        if (host.endsWith(suffix) || host === root) {
          return { host, matchedGroup: group.name, matchedRule: rawRule, direct: true, reason: `命中泛域名 ${rawRule}` };
        }
      } else if (rule.startsWith('.') && (host.endsWith(rule) || host === rule.slice(1))) {
        return { host, matchedGroup: group.name, matchedRule: rawRule, direct: true, reason: `命中域名后缀 ${rawRule}` };
      } else if (rule.includes('/') && ipInCidr(host, rule)) {
        return { host, matchedGroup: group.name, matchedRule: rawRule, direct: true, reason: `命中私网段 ${rawRule}` };
      }
    }
  }

  if (!proxyEnabled) {
    return { host, direct: true, reason: '代理总开关当前已关闭 → 默认直连' };
  }

  return {
    host,
    direct: false,
    reason: `PROXY http://${httpEndpoint || '127.0.0.1:7897'}`,
  };
}
