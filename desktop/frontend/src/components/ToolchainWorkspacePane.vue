<script setup lang="ts">
import { computed, ref } from 'vue';
import {
  Check,
  Code2,
  Copy,
  Cpu,
  FileCode2,
  FolderGit2,
  GitBranch,
  Globe2,
  KeyRound,
  LoaderCircle,
  Package,
  Plus,
  Server,
  ShieldCheck,
  Terminal,
  Trash2,
  WandSparkles,
} from 'lucide-vue-next';
import type { ScopeState, Settings } from '../api';
import { CA_PRESET_PATHS, TOOL_RECIPES } from '../studio/catalog';
import {
  buildCaEnvPairs,
  buildCaVerifyCommand,
  buildToolConfigSnippet,
  buildWorkspaceCommands,
} from '../studio/recipes';
import type {
  BypassGroup,
  CaCertConfig,
  ToolRecipeMeta,
  ToolSectionTab,
  WorkspaceProfile,
} from '../studio/types';

const props = defineProps<{
  isMac: boolean;
  readOnly: boolean;
  busy: boolean;
  working: string;
  supportedScopes: string[];
  scopes: ScopeState[];
  settings: Settings;
  bypassGroups: BypassGroup[];
  caConfig: CaCertConfig;
  workspaces: WorkspaceProfile[];
  gitDomainScoped: boolean;
}>();

const emit = defineEmits<{
  (e: 'toggle-scope', scope: ScopeState): void;
  (e: 'enable-supported'): void;
  (e: 'clear-all'): void;
  (e: 'copy-text', text: string, label: string): void;
  (e: 'update:gitDomainScoped', value: boolean): void;
  (e: 'update-ca', patch: Partial<CaCertConfig>): void;
  (e: 'add-workspace', ws: WorkspaceProfile): void;
  (e: 'update-workspace', id: string, patch: Partial<WorkspaceProfile>): void;
  (e: 'remove-workspace', id: string): void;
  (e: 'open-context', event: MouseEvent, items: Array<{ label: string; hint?: string; run: () => void }>): void;
}>();

const sectionTab = ref<ToolSectionTab>('global');
const sectionIdx = computed(() =>
  sectionTab.value === 'global' ? 0 : sectionTab.value === 'workspace' ? 1 : 2,
);

const visibleTools = computed(() =>
  TOOL_RECIPES.filter(t => {
    if (t.id === 'environment' && props.isMac) return false;
    return true;
  }),
);

const selectedToolId = ref<string>('git');
const inspectorTab = ref<'config' | 'verify'>('config');
const selectedTool = computed<ToolRecipeMeta>(
  () => visibleTools.value.find(t => t.id === selectedToolId.value) ?? visibleTools.value[0],
);

function findLiveScope(tool: ToolRecipeMeta): ScopeState | undefined {
  if (!tool.backendScope) return undefined;
  if (tool.backendScope === 'system') {
    return props.scopes.find(s => s.id === 'system' || s.id === 'windows');
  }
  return props.scopes.find(s => s.id === tool.backendScope);
}

function isNativeManaged(tool: ToolRecipeMeta): boolean {
  const s = findLiveScope(tool);
  return !!s && props.supportedScopes.includes(s.id);
}

function isToolEnabled(tool: ToolRecipeMeta): boolean {
  const s = findLiveScope(tool);
  return !!(s && s.readable && s.enabled);
}

const activeNativeCount = computed(
  () => props.scopes.filter(s => s.readable && s.enabled).length,
);

const toolSnippet = computed(() =>
  buildToolConfigSnippet(selectedTool.value.id, inspectorTab.value, props.settings, {
    isMac: props.isMac,
    gitDomainScoped: props.gitDomainScoped,
    bypassGroups: props.bypassGroups,
    ca: props.caConfig,
    liveScope: findLiveScope(selectedTool.value),
  }),
);

const ICON_MAP: Record<string, unknown> = {
  Globe2,
  GitBranch,
  Package,
  Terminal,
  KeyRound,
  Cpu,
  Code2,
  FileCode2,
  Server,
  WandSparkles,
};
function iconFor(name: string) {
  return ICON_MAP[name] ?? Terminal;
}

/* Hold-to-confirm clear all (950ms hold prevents accidental proxy wipe) */
const holdingClear = ref(false);
let holdTimer: ReturnType<typeof setTimeout> | undefined;
function startHold(e: PointerEvent) {
  if (e.button !== 0 || props.readOnly || props.busy || activeNativeCount.value === 0) return;
  (e.currentTarget as HTMLElement)?.setPointerCapture?.(e.pointerId);
  holdingClear.value = true;
  clearTimeout(holdTimer);
  holdTimer = setTimeout(() => {
    holdingClear.value = false;
    emit('clear-all');
  }, 950);
}
function cancelHold() {
  clearTimeout(holdTimer);
  holdingClear.value = false;
}

/* Keyboard ArrowUp / ArrowDown navigation on tool list */
function onToolListKeydown(e: KeyboardEvent) {
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
  e.preventDefault();
  const list = visibleTools.value;
  const idx = Math.max(0, list.findIndex(t => t.id === selectedTool.value.id));
  const next = list[(idx + (e.key === 'ArrowDown' ? 1 : -1) + list.length) % list.length];
  if (next) selectedToolId.value = next.id;
}

function onToolContextMenu(e: MouseEvent, tool: ToolRecipeMeta) {
  e.preventDefault();
  const live = findLiveScope(tool);
  const verifyCmd = props.isMac ? tool.verifyCmdMac : tool.verifyCmdWin;
  const items: Array<{ label: string; hint?: string; run: () => void }> = [];
  if (live && !props.readOnly && live.readable) {
    items.push({
      label: `${live.enabled ? '关闭' : '开启'} ${tool.name}`,
      hint: 'Switch',
      run: () => emit('toggle-scope', live),
    });
  }
  items.push(
    {
      label: '复制终端验证命令',
      hint: 'Copy',
      run: () => emit('copy-text', verifyCmd, `已复制 ${tool.name} 验证命令`),
    },
    {
      label: '复制完整配置模板',
      hint: 'Snippet',
      run: () => {
        selectedToolId.value = tool.id;
        inspectorTab.value = 'config';
        emit(
          'copy-text',
          buildToolConfigSnippet(tool.id, 'config', props.settings, {
            isMac: props.isMac,
            gitDomainScoped: props.gitDomainScoped,
            bypassGroups: props.bypassGroups,
            ca: props.caConfig,
            liveScope: live,
          }),
          `已复制 ${tool.name} 配置片段`,
        );
      },
    },
  );
  emit('open-context', e, items);
}

/* Workspace-scoped local proxy profiles */
const selectedWsId = ref<string>(props.workspaces[0]?.id ?? '');
const wsScriptMode = ref<'apply' | 'clean'>('apply');
const newWsName = ref('');
const newWsPath = ref('');
const selectedWorkspace = computed<WorkspaceProfile | undefined>(
  () => props.workspaces.find(w => w.id === selectedWsId.value) ?? props.workspaces[0],
);

const workspaceSnippet = computed(() => {
  if (!selectedWorkspace.value) return '';
  return buildWorkspaceCommands(
    selectedWorkspace.value,
    wsScriptMode.value,
    props.settings,
    props.isMac,
    props.caConfig,
  );
});

function createWorkspace() {
  const path = newWsPath.value.trim();
  if (!path) return;
  const name = newWsName.value.trim() || path.split(/[\\/]/).filter(Boolean).pop() || '本地项目';
  const id = `ws-${Date.now()}`;
  emit('add-workspace', {
    id,
    name,
    path,
    gitLocal: true,
    npmLocal: true,
    cargoLocal: false,
    dotenvLocal: false,
    note: '局部代理配置，不影响全局 ~/.gitconfig',
  });
  selectedWsId.value = id;
  newWsName.value = '';
  newWsPath.value = '';
}

/* CA certificate presets */
const caPairs = computed(() => buildCaEnvPairs(props.caConfig));
const caVerifyCmd = computed(() => buildCaVerifyCommand(props.caConfig, props.settings, props.isMac));
function pickCaPreset(preset: CaCertConfig['preset']) {
  const meta = CA_PRESET_PATHS[preset];
  emit('update-ca', {
    preset,
    certPath: props.isMac ? meta.mac : meta.win,
  });
}

/* Split resizer */
const inspWidth = ref(344);
const draggingSplit = ref(false);
function startSplitDrag(e: PointerEvent) {
  e.preventDefault();
  const el = e.currentTarget as HTMLElement;
  const parent = el.parentElement;
  if (!parent) return;
  el.setPointerCapture(e.pointerId);
  draggingSplit.value = true;
  const rect = parent.getBoundingClientRect();
  const onMove = (ev: PointerEvent) => {
    inspWidth.value = Math.round(Math.min(450, Math.max(260, rect.right - ev.clientX)));
  };
  const onUp = () => {
    draggingSplit.value = false;
    el.removeEventListener('pointermove', onMove);
    el.removeEventListener('pointerup', onUp);
  };
  el.addEventListener('pointermove', onMove);
  el.addEventListener('pointerup', onUp);
}
</script>

<template>
  <div style="display:flex;flex-direction:column;flex:1;min-height:0;">
    <!-- Sub-Navigation Bar: Global Toolchain / Workspace-Scoped Proxy / Self-Signed CA Trust -->
    <div style="padding:8px 14px;background:var(--inspector-bg);border-bottom:1px solid var(--hairline);display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;">
      <div class="segmented" role="tablist" aria-label="研发工具链模式切换" :style="{ '--seg-count': 3, '--seg-idx': sectionIdx }">
        <div class="seg-slider" />
        <button type="button" role="tab" class="seg-item" :aria-selected="sectionTab === 'global'" @click="sectionTab = 'global'">
          全局工具链 ({{ visibleTools.length }})
        </button>
        <button type="button" role="tab" class="seg-item" :aria-selected="sectionTab === 'workspace'" @click="sectionTab = 'workspace'">
          项目局部代理 ({{ workspaces.length }})
        </button>
        <button type="button" role="tab" class="seg-item" :aria-selected="sectionTab === 'ca'" @click="sectionTab = 'ca'">
          CA 证书与认证 {{ caConfig.enabled ? '· 已启用' : '' }}
        </button>
      </div>

      <div v-if="sectionTab === 'global'" style="display:flex;align-items:center;gap:6px;">
        <button
          type="button"
          class="btn"
          :disabled="readOnly || busy || !supportedScopes.length"
          @click="emit('enable-supported')"
        >
          一键开启受管项
        </button>
        <button
          type="button"
          class="btn btn-danger hold-btn"
          :class="{ holding: holdingClear }"
          :disabled="readOnly || busy || activeNativeCount === 0"
          title="按住约 1 秒关闭全部已写入代理，轻点松手自动取消"
          @pointerdown="startHold"
          @pointerup="cancelHold"
          @pointercancel="cancelHold"
          @lostpointercapture="cancelHold"
        >
          <span class="hold-fill" />
          <span style="position:relative;z-index:1;">长按清空全部</span>
        </button>
      </div>
    </div>

    <!-- TAB 1: Global Developer Toolchain Matrix -->
    <div
      v-if="sectionTab === 'global'"
      class="hsplit"
      :style="{ '--insp-w': inspWidth + 'px' }"
    >
      <div
        class="pane-scroll"
        tabindex="0"
        aria-label="研发工具链列表（支持上下方向键与右键快捷菜单）"
        @keydown="onToolListKeydown"
      >
        <div class="group-header">
          <span class="group-header-title">受管范围与研发工具模板（右键行打开快捷菜单）</span>
          <span class="chip-tag mono">{{ activeNativeCount }}/{{ supportedScopes.length }} 原生接管</span>
        </div>

        <div class="inset-card">
          <div
            v-for="tool in visibleTools"
            :key="tool.id"
            class="row-item interactive-row"
            :class="{
              selected: selectedTool.id === tool.id,
              broken: findLiveScope(tool) && !findLiveScope(tool)!.readable,
            }"
            style="cursor:pointer;"
            @click="selectedToolId = tool.id"
            @contextmenu="onToolContextMenu($event, tool)"
          >
            <div class="row-lead">
              <span class="squircle" :class="`sq-${tool.tone}`">
                <component :is="iconFor(tool.icon)" :size="15" />
              </span>
              <div class="row-copy">
                <strong>{{ tool.name }}</strong>
                <small class="mono">
                  {{ findLiveScope(tool)?.error || findLiveScope(tool)?.target || (isMac ? tool.configPathMac : tool.configPathWin) }}
                </small>
              </div>
            </div>

            <div class="row-trail" @click.stop>
              <template v-if="isNativeManaged(tool)">
                <span
                  class="chip-tag"
                  :class="!findLiveScope(tool)?.readable ? 'tag-err' : isToolEnabled(tool) ? 'tag-ok' : ''"
                >
                  {{ !findLiveScope(tool)?.readable ? '读取异常' : isToolEnabled(tool) ? '已写入' : '直连' }}
                </span>
                <LoaderCircle v-if="working === findLiveScope(tool)?.id" :size="16" class="spin" />
                <button
                  v-else
                  type="button"
                  role="switch"
                  class="ios-switch"
                  :aria-checked="isToolEnabled(tool)"
                  :aria-label="`切换 ${tool.name}`"
                  :disabled="readOnly || busy || !findLiveScope(tool)?.readable"
                  @click="emit('toggle-scope', findLiveScope(tool)!)"
                />
              </template>
              <template v-else>
                <span class="chip-tag tag-blue">一键模板</span>
                <button
                  type="button"
                  class="btn"
                  style="height:24px;padding:0 8px;"
                  @click="selectedToolId = tool.id; emit('copy-text', buildToolConfigSnippet(tool.id, 'config', settings, { isMac, gitDomainScoped, bypassGroups, ca: caConfig }), `已复制 ${tool.name} 配置`)"
                >
                  <Copy :size="12" />复制
                </button>
              </template>
            </div>
          </div>
        </div>
      </div>

      <div class="split-divider" :class="{ dragging: draggingSplit }" @pointerdown="startSplitDrag" />

      <aside class="pane-inspector" aria-label="配置文件预览与验证检查器">
        <div style="display:flex;align-items:center;gap:10px;">
          <span class="squircle sq-lg" :class="`sq-${selectedTool.tone}`">
            <component :is="iconFor(selectedTool.icon)" :size="17" />
          </span>
          <div style="min-width:0;flex:1;">
            <strong style="font-size:var(--fs-lg);display:block;letter-spacing:-0.01em;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">
              {{ selectedTool.name }}
            </strong>
            <span class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);display:block;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">
              {{ findLiveScope(selectedTool)?.target || (isMac ? selectedTool.configPathMac : selectedTool.configPathWin) }}
            </span>
          </div>
        </div>

        <p style="font-size:var(--fs-xs);color:var(--text-sec);line-height:1.5;">
          {{ selectedTool.subtitle }}
        </p>

        <div v-if="selectedTool.id === 'git'" class="group-block">
          <span style="font-size:var(--fs-xs);color:var(--text-sec);">Git HTTPS 模板作用域</span>
          <div class="segmented" style="width:100%;" :style="{ '--seg-count': 2, '--seg-idx': gitDomainScoped ? 0 : 1 }">
            <div class="seg-slider" />
            <button type="button" class="seg-item" :class="{ active: gitDomainScoped }" @click="emit('update:gitDomainScoped', true)">
              仅海外代码托管
            </button>
            <button type="button" class="seg-item" :class="{ active: !gitDomainScoped }" @click="emit('update:gitDomainScoped', false)">
              全局所有 HTTPS
            </button>
          </div>
        </div>

        <div class="segmented" style="width:100%;" :style="{ '--seg-count': 2, '--seg-idx': inspectorTab === 'config' ? 0 : 1 }">
          <div class="seg-slider" />
          <button type="button" class="seg-item" :class="{ active: inspectorTab === 'config' }" @click="inspectorTab = 'config'">
            配置内容预览
          </button>
          <button type="button" class="seg-item" :class="{ active: inspectorTab === 'verify' }" @click="inspectorTab = 'verify'">
            终端验证命令
          </button>
        </div>

        <pre
          class="code-pane selectable"
          style="flex:1;"
          title="单击直接复制此代码片段"
          @click="emit('copy-text', toolSnippet, `已复制 ${selectedTool.name} ${inspectorTab === 'verify' ? '验证命令' : '配置片段'}`)"
        >{{ toolSnippet }}</pre>

        <div style="display:flex;gap:6px;">
          <button
            type="button"
            class="btn btn-primary"
            style="flex:1;"
            @click="emit('copy-text', toolSnippet, `已复制 ${selectedTool.name} ${inspectorTab === 'verify' ? '验证命令' : '配置片段'}`)"
          >
            <Copy :size="13" />复制当前代码片段
          </button>
        </div>
      </aside>
    </div>

    <!-- TAB 2: Workspace-Scoped Local Proxy (Zero Global Pollution!) -->
    <div v-else-if="sectionTab === 'workspace'" class="hsplit master-narrow">
      <div class="pane-scroll">
        <div class="group-header">
          <span class="group-header-title">本地项目工作区（仅单项目走代理）</span>
        </div>

        <form class="inset-card" style="padding:10px;display:flex;flex-direction:column;gap:8px;" @submit.prevent="createWorkspace">
          <input v-model="newWsName" class="field-input" placeholder="项目别名（可选，如 OpenAI SDK）" />
          <div style="display:flex;gap:6px;">
            <input v-model="newWsPath" class="field-input mono" placeholder="项目路径，如 ~/Projects/my-app" required />
            <button type="submit" class="btn btn-primary"><Plus :size="13" />添加</button>
          </div>
        </form>

        <div v-if="workspaces.length" class="inset-card">
          <div
            v-for="ws in workspaces"
            :key="ws.id"
            class="row-item interactive-row"
            :class="{ selected: selectedWorkspace?.id === ws.id }"
            style="cursor:pointer;"
            @click="selectedWsId = ws.id"
          >
            <div class="row-lead">
              <span class="squircle sq-indigo"><FolderGit2 :size="15" /></span>
              <div class="row-copy">
                <strong>{{ ws.name }}</strong>
                <small class="mono">{{ ws.path }}</small>
              </div>
            </div>
            <button
              type="button"
              class="tb-icon-btn"
              title="移除工作区"
              aria-label="移除工作区"
              @click.stop="emit('remove-workspace', ws.id)"
            >
              <Trash2 :size="13" />
            </button>
          </div>
        </div>
        <div v-else class="inset-card empty-state">
          <span>暂无局部项目配置，在上方输入项目目录即可生成单仓库专属代理脚本。</span>
        </div>
      </div>

      <div class="split-divider" />

      <aside class="pane-inspector" aria-label="项目级局部代理脚本生成器">
        <template v-if="selectedWorkspace">
          <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;">
            <div style="min-width:0;">
              <strong style="font-size:var(--fs-lg);display:block;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">
                {{ selectedWorkspace.name }}
              </strong>
              <span class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);">{{ selectedWorkspace.path }}</span>
            </div>
            <span class="chip-tag tag-ok">零全局污染</span>
          </div>

          <div class="inset-card">
            <div class="row-item interactive-row" style="min-height:38px;cursor:pointer;" @click="emit('update-workspace', selectedWorkspace.id, { gitLocal: !selectedWorkspace.gitLocal })">
              <span style="font-size:var(--fs-xs);">Git 仓库级配置 (<code class="mono">.git/config --local</code>)</span>
              <button type="button" role="switch" class="ios-switch" :aria-checked="selectedWorkspace.gitLocal" @click.stop="emit('update-workspace', selectedWorkspace.id, { gitLocal: !selectedWorkspace.gitLocal })" />
            </div>
            <div class="row-item interactive-row" style="min-height:38px;cursor:pointer;" @click="emit('update-workspace', selectedWorkspace.id, { npmLocal: !selectedWorkspace.npmLocal })">
              <span style="font-size:var(--fs-xs);">项目级 Node 包管理 (<code class="mono">--location=project</code>)</span>
              <button type="button" role="switch" class="ios-switch" :aria-checked="selectedWorkspace.npmLocal" @click.stop="emit('update-workspace', selectedWorkspace.id, { npmLocal: !selectedWorkspace.npmLocal })" />
            </div>
            <div class="row-item interactive-row" style="min-height:38px;cursor:pointer;" @click="emit('update-workspace', selectedWorkspace.id, { cargoLocal: !selectedWorkspace.cargoLocal })">
              <span style="font-size:var(--fs-xs);">项目级 Rust Cargo (<code class="mono">.cargo/config.toml</code>)</span>
              <button type="button" role="switch" class="ios-switch" :aria-checked="selectedWorkspace.cargoLocal" @click.stop="emit('update-workspace', selectedWorkspace.id, { cargoLocal: !selectedWorkspace.cargoLocal })" />
            </div>
            <div class="row-item interactive-row" style="min-height:38px;cursor:pointer;" @click="emit('update-workspace', selectedWorkspace.id, { dotenvLocal: !selectedWorkspace.dotenvLocal })">
              <span style="font-size:var(--fs-xs);">生成本地环境文件 (<code class="mono">.env.proxy.local</code>)</span>
              <button type="button" role="switch" class="ios-switch" :aria-checked="selectedWorkspace.dotenvLocal" @click.stop="emit('update-workspace', selectedWorkspace.id, { dotenvLocal: !selectedWorkspace.dotenvLocal })" />
            </div>
          </div>

          <div class="segmented" style="width:100%;" :style="{ '--seg-count': 2, '--seg-idx': wsScriptMode === 'apply' ? 0 : 1 }">
            <div class="seg-slider" />
            <button type="button" class="seg-item" :class="{ active: wsScriptMode === 'apply' }" @click="wsScriptMode = 'apply'">
              注入局部代理脚本
            </button>
            <button type="button" class="seg-item" :class="{ active: wsScriptMode === 'clean' }" @click="wsScriptMode = 'clean'">
              一键清理回退脚本
            </button>
          </div>

          <pre
            class="code-pane selectable"
            style="flex:1;"
            title="单击复制工作区脚本"
            @click="emit('copy-text', workspaceSnippet, `已复制「${selectedWorkspace.name}」${wsScriptMode === 'apply' ? '局部注入' : '清理回退'}脚本`)"
          >{{ workspaceSnippet }}</pre>

          <button
            type="button"
            class="btn btn-primary"
            @click="emit('copy-text', workspaceSnippet, `已复制「${selectedWorkspace.name}」${wsScriptMode === 'apply' ? '局部注入' : '清理回退'}脚本`)"
          >
            <Copy :size="13" />复制并在终端执行
          </button>
        </template>
      </aside>
    </div>

    <!-- TAB 3: Self-Signed CA Certificate Trust Chain & Proxy Auth -->
    <div v-else class="hsplit">
      <div class="pane-scroll">
        <div class="smart-banner info">
          <div style="display:flex;align-items:center;gap:8px;">
            <ShieldCheck :size="16" style="color:var(--accent);flex-shrink:0;" />
            <span style="font-size:var(--fs-xs);">
              配合 <strong>Proxyman / mitmproxy / Charles / 企业网关</strong> 使用时，开启后所有终端与工作区命令将自动携带根证书信任链，彻底解决 <code class="mono">SELF_SIGNED_CERT_IN_CHAIN</code>。
            </span>
          </div>
          <button
            type="button"
            role="switch"
            class="ios-switch"
            :aria-checked="caConfig.enabled"
            aria-label="启用自签名 CA 证书注入"
            @click="emit('update-ca', { enabled: !caConfig.enabled })"
          />
        </div>

        <div class="group-block">
          <div class="group-header"><span>常用抓包与网关根证书预设</span></div>
          <div class="preset-grid">
            <button
              v-for="(meta, key) in CA_PRESET_PATHS"
              :key="key"
              type="button"
              class="preset-tile"
              :class="{ active: caConfig.preset === key }"
              @click="pickCaPreset(key as CaCertConfig['preset'])"
            >
              <div style="min-width:0;">
                <strong style="font-size:var(--fs-sm);display:block;">{{ meta.label }}</strong>
                <span class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">
                  {{ isMac ? meta.mac : meta.win }}
                </span>
              </div>
              <Check v-if="caConfig.preset === key" :size="14" style="color:var(--accent);flex-shrink:0;" />
            </button>
          </div>
        </div>

        <div class="group-block">
          <div class="group-header"><span>PEM 根证书路径与注入目标运行时</span></div>
          <div class="inset-card">
            <div class="row-item">
              <label for="caPathField" class="kv-label">PEM 证书路径</label>
              <input
                id="caPathField"
                class="field-input mono"
                style="max-width:340px;"
                :value="caConfig.certPath"
                placeholder="输入 .pem / .crt 证书路径"
                @input="emit('update-ca', { certPath: ($event.target as HTMLInputElement).value, preset: 'custom' })"
              />
            </div>
            <div class="row-item interactive-row" style="cursor:pointer;" @click="emit('update-ca', { injectNode: !caConfig.injectNode })">
              <div class="row-copy">
                <strong>Node.js / Bun / Electron 信任链</strong>
                <small class="mono">NODE_EXTRA_CA_CERTS + NODE_USE_ENV_PROXY=1 + npm cafile</small>
              </div>
              <button type="button" role="switch" class="ios-switch" :aria-checked="caConfig.injectNode" @click.stop="emit('update-ca', { injectNode: !caConfig.injectNode })" />
            </div>
            <div class="row-item interactive-row" style="cursor:pointer;" @click="emit('update-ca', { injectPython: !caConfig.injectPython })">
              <div class="row-copy">
                <strong>Python / OpenSSL / httpx / requests</strong>
                <small class="mono">SSL_CERT_FILE + REQUESTS_CA_BUNDLE + PIP_CERT</small>
              </div>
              <button type="button" role="switch" class="ios-switch" :aria-checked="caConfig.injectPython" @click.stop="emit('update-ca', { injectPython: !caConfig.injectPython })" />
            </div>
            <div class="row-item interactive-row" style="cursor:pointer;" @click="emit('update-ca', { injectGitCargo: !caConfig.injectGitCargo })">
              <div class="row-copy">
                <strong>Git & Rust Cargo TLS 校验</strong>
                <small class="mono">GIT_SSL_CAINFO + CARGO_HTTP_CAINFO</small>
              </div>
              <button type="button" role="switch" class="ios-switch" :aria-checked="caConfig.injectGitCargo" @click.stop="emit('update-ca', { injectGitCargo: !caConfig.injectGitCargo })" />
            </div>
          </div>
        </div>

        <div class="group-block">
          <div class="group-header"><span>可选：企业代理账密认证（仅合成至脚本预览，不明文落盘）</span></div>
          <div class="inset-card" style="padding:10px 12px;display:grid;grid-template-columns:1fr 1fr;gap:8px;">
            <input
              class="field-input mono"
              placeholder="代理用户名 (可选)"
              :value="caConfig.proxyAuthUser"
              @input="emit('update-ca', { proxyAuthUser: ($event.target as HTMLInputElement).value })"
            />
            <input
              type="password"
              class="field-input mono"
              placeholder="代理密码 (可选)"
              :value="caConfig.proxyAuthPass"
              @input="emit('update-ca', { proxyAuthPass: ($event.target as HTMLInputElement).value })"
            />
          </div>
        </div>
      </div>

      <div class="split-divider" />

      <aside class="pane-inspector" aria-label="CA 证书环境变量预览">
        <div class="group-header">
          <span>当前合成的证书信任环境变量</span>
          <span class="chip-tag" :class="caConfig.enabled ? 'tag-ok' : ''">{{ caConfig.enabled ? `${caPairs.length} 项生效` : '未启用' }}</span>
        </div>

        <pre
          class="code-pane selectable"
          style="flex:1;"
          @click="emit('copy-text', caPairs.map(([k, v]) => `export ${k}='${v}'`).join('\n') || '# 请先开启右上角 CA 证书注入开关', '已复制 CA 证书环境变量')"
        >{{ caPairs.length ? caPairs.map(([k, v]) => `export ${k}="${v}"`).join('\n') : '# 开启上方开关后，概览页与工具链复制的所有终端命令都会自动附带所选 CA 证书变量。' }}</pre>

        <div class="group-header"><span>TLS 握手连通性验证命令（单击复制）</span></div>
        <pre
          class="code-pane selectable"
          @click="emit('copy-text', caVerifyCmd, '已复制 CA 证书握手测试命令')"
        >{{ caVerifyCmd }}</pre>
      </aside>
    </div>
  </div>
</template>
