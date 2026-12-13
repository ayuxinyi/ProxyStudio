<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import {
  Copy,
  Download,
  FolderOpen,
  LoaderCircle,
  RefreshCw,
  Search,
  Sparkles,
  X,
} from 'lucide-vue-next';
import type {
  Capabilities,
  ManagedApp,
  PlanPreview,
  Prefs,
  ProcessNode,
  Snapshot,
  UpdateInfo,
} from '../api';
import { TROUBLESHOOT_GUIDES } from '../studio/catalog';
import type { ThemeMode } from '../studio/types';

export interface SpotlightAction {
  id: string;
  title: string;
  hint: string;
  run: () => void;
}

const props = defineProps<{
  capabilities?: Capabilities;
  isMac: boolean;
  rustTrayPilot: boolean;
  busy: boolean;
  working: string;
  theme: ThemeMode;
  appVersion: string;

  /* Spotlight */
  showSpotlight: boolean;
  spotlightActions: SpotlightAction[];

  /* Preferences & Updater */
  showSettings: boolean;
  prefs: Prefs;
  confirmedPrefs?: Prefs;
  savingPrefs: boolean;
  checkingUpdate: boolean;
  checkText?: { ok: boolean; text: string };
  showUpdate: boolean;
  update?: UpdateInfo;
  installing: boolean;
  progressPct: number;
  progress?: { done: number; total: number };
  updateError: string;
  mainNotes?: { title: string; items: Array<Array<{ t: string; b?: boolean; c?: boolean }>> };
  otherNotes: Array<{ title: string; items: Array<Array<{ t: string; b?: boolean; c?: boolean }>> }>;

  /* App Sandbox Modals */
  editor?: ManagedApp;
  kindText: string;
  runningPicker: boolean;
  runningPrograms: ProcessNode[];
  processPlan?: { preview: PlanPreview; force: boolean; message?: string };
  confirmDelete?: ManagedApp;

  /* Snapshot Restore Modal */
  confirmRestore?: { snapshot: Snapshot; undo: boolean };
  snapshotTargetText: string;

  /* Quick Troubleshoot Guide Modal */
  showGuideModal: boolean;
}>();

const emit = defineEmits<{
  (e: 'dismiss'): void;
  (e: 'close-spotlight'): void;
  (e: 'close-guide'): void;
  (e: 'set-theme', theme: ThemeMode): void;
  (e: 'toggle-pref', key: 'closeToTray' | 'autoUpdate'): void;
  (e: 'check-update'): void;
  (e: 'open-update'): void;
  (e: 'install-update'): void;
  (e: 'later-update'): void;
  (e: 'open-url', url: string): void;
  (e: 'pick-for-editor'): void;
  (e: 'save-editor'): void;
  (e: 'import-running', node: ProcessNode, restart: boolean): void;
  (e: 'execute-plan'): void;
  (e: 'delete-app'): void;
  (e: 'execute-restore'): void;
  (e: 'copy-text', text: string, label: string): void;
}>();

/* Spotlight with full ArrowUp / ArrowDown / Enter keyboard navigation! */
const spQuery = ref('');
const spIndex = ref(0);
const spInputRef = ref<HTMLInputElement | null>(null);

const filteredSpotlight = computed(() => {
  const kw = spQuery.value.trim().toLowerCase();
  return kw
    ? props.spotlightActions.filter(a => `${a.title} ${a.hint}`.toLowerCase().includes(kw))
    : props.spotlightActions;
});

watch(
  () => props.showSpotlight,
  async open => {
    if (open) {
      spQuery.value = '';
      spIndex.value = 0;
      await nextTick();
      spInputRef.value?.focus();
    }
  },
);

watch(spQuery, () => {
  spIndex.value = 0;
});

function onSpotlightKeydown(e: KeyboardEvent) {
  const list = filteredSpotlight.value;
  if (e.key === 'ArrowDown') {
    e.preventDefault();
    if (list.length) spIndex.value = (spIndex.value + 1) % list.length;
  } else if (e.key === 'ArrowUp') {
    e.preventDefault();
    if (list.length) spIndex.value = (spIndex.value - 1 + list.length) % list.length;
  } else if (e.key === 'Enter') {
    e.preventDefault();
    const chosen = list[spIndex.value];
    if (chosen) {
      emit('close-spotlight');
      chosen.run();
    }
  } else if (e.key === 'Escape') {
    e.preventDefault();
    emit('close-spotlight');
  }
}

/* Running Process Picker IME-safe search */
const runningQuery = ref('');
watch(
  () => props.runningPicker,
  open => {
    if (open) runningQuery.value = '';
  },
);
const filteredRunning = computed(() => {
  const kw = runningQuery.value.trim().toLowerCase();
  return kw
    ? props.runningPrograms.filter(p => `${p.name} ${p.title} ${p.path}`.toLowerCase().includes(kw))
    : props.runningPrograms;
});

/* Troubleshooting Guide Quick Drawer search */
const guideQuery = ref('');
const filteredGuides = computed(() => {
  const kw = guideQuery.value.trim().toLowerCase();
  return kw
    ? TROUBLESHOOT_GUIDES.filter(g => `${g.title} ${g.summary} ${g.bullets.join(' ')}`.toLowerCase().includes(kw))
    : TROUBLESHOOT_GUIDES;
});

function formatBytes(n?: number): string {
  if (!n) return '';
  if (n >= 1048576) return `${(n / 1048576).toFixed(1)} MB`;
  if (n >= 1024) return `${(n / 1024).toFixed(0)} KB`;
  return `${n} B`;
}
</script>

<template>
  <!-- 1. Instant Spotlight Command Palette (0ms open per $animate Rule #1 + ArrowUp/Down/Enter!) -->
  <div
    v-if="showSpotlight"
    class="modal-backdrop"
    role="dialog"
    aria-modal="true"
    aria-label="Spotlight 快捷动作面板"
    @click.self="emit('close-spotlight')"
  >
    <div class="modal-sheet instant-sheet" @keydown="onSpotlightKeydown">
      <div class="sheet-head">
        <strong class="sheet-title">Spotlight 快捷命令</strong>
        <div style="display:flex;align-items:center;gap:6px;">
          <span class="chip-tag mono">↑↓ 选择 · ↵ 执行</span>
          <button type="button" class="btn" style="height:24px;padding:0 8px;" @click="emit('close-spotlight')">ESC</button>
        </div>
      </div>

      <div style="position:relative;">
        <Search :size="14" style="position:absolute;left:10px;top:7px;color:var(--text-muted);pointer-events:none;" />
        <input
          ref="spInputRef"
          v-model="spQuery"
          class="field-input"
          style="height:32px;padding-left:30px;font-size:var(--fs-sm);"
          placeholder="搜索命令：开关代理、嗅探端口、CA 证书、切换主题、检查更新…"
        />
      </div>

      <div v-if="filteredSpotlight.length" class="inset-card" style="max-height:270px;overflow-y:auto;">
        <button
          v-for="(act, idx) in filteredSpotlight"
          :key="act.id"
          type="button"
          class="row-item interactive-row"
          :class="{ selected: idx === spIndex }"
          style="width:100%;text-align:left;min-height:38px;"
          @mouseenter="spIndex = idx"
          @click="emit('close-spotlight'); act.run()"
        >
          <span style="font-size:var(--fs-sm);">{{ act.title }}</span>
          <span class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);">{{ act.hint }}</span>
        </button>
      </div>
      <div v-else class="inset-card empty-state">
        <span>未找到匹配「{{ spQuery }}」的快捷命令</span>
      </div>
    </div>
  </div>

  <!-- 2. Preferences, Theme & Software Update Center (⌘,) -->
  <Transition name="modal-fade">
    <div
      v-if="showSettings"
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="偏好设置与关于"
      @click.self="emit('dismiss')"
    >
      <div class="modal-sheet">
        <div class="sheet-head">
          <strong class="sheet-title">偏好设置与版本中心</strong>
          <button type="button" class="tb-icon-btn" aria-label="关闭" @click="emit('dismiss')"><X :size="16" /></button>
        </div>

        <div class="group-block">
          <span style="font-size:var(--fs-xs);color:var(--text-sec);">界面外观材质</span>
          <div class="segmented" style="width:100%;" :style="{ '--seg-count': 2, '--seg-idx': theme === 'dark' ? 0 : 1 }">
            <div class="seg-slider" />
            <button type="button" class="seg-item" :class="{ active: theme === 'dark' }" @click="emit('set-theme', 'dark')">
              Sequoia 深色毛玻璃
            </button>
            <button type="button" class="seg-item" :class="{ active: theme === 'light' }" @click="emit('set-theme', 'light')">
              Tahoe 浅色半透材质
            </button>
          </div>
        </div>

        <div v-if="capabilities?.tray || capabilities?.autoUpdate" class="inset-card">
          <div
            v-if="capabilities?.tray"
            class="row-item interactive-row"
            style="cursor:pointer;"
            @click="emit('toggle-pref', 'closeToTray')"
          >
            <div class="row-copy">
              <strong>{{ rustTrayPilot ? '关闭窗口后留在菜单栏（本次会话）' : '关闭窗口时最小化到系统托盘' }}</strong>
              <small>{{ rustTrayPilot ? '从顶部菜单栏 PS 图标可恢复窗口或彻底退出' : '点击窗口关闭按钮后在后台驻留，托盘右键可快速退出' }}</small>
            </div>
            <button
              type="button"
              role="switch"
              class="ios-switch"
              :aria-checked="prefs.closeToTray"
              :disabled="savingPrefs || !confirmedPrefs"
              @click.stop="emit('toggle-pref', 'closeToTray')"
            />
          </div>

          <div
            v-if="capabilities?.autoUpdate"
            class="row-item interactive-row"
            style="cursor:pointer;"
            @click="emit('toggle-pref', 'autoUpdate')"
          >
            <div class="row-copy">
              <strong>启动时自动检查 GitHub 新版本</strong>
              <small>通过 SHA-256 哈希严格校验安装包完整性后再替换重启</small>
            </div>
            <button
              type="button"
              role="switch"
              class="ios-switch"
              :aria-checked="prefs.autoUpdate"
              :disabled="savingPrefs || !confirmedPrefs"
              @click.stop="emit('toggle-pref', 'autoUpdate')"
            />
          </div>
        </div>

        <div class="inset-card">
          <div class="row-item">
            <div class="row-copy">
              <strong>ProxyStudio 桌面客户端</strong>
              <small class="mono">当前版本 {{ appVersion === 'preview' ? '预览版' : `v${appVersion || 'dev'}` }} · 每次变更前自动创建原子快照</small>
            </div>
            <button
              v-if="capabilities?.autoUpdate"
              type="button"
              class="btn"
              :disabled="checkingUpdate"
              @click="emit('check-update')"
            >
              <LoaderCircle v-if="checkingUpdate" :size="13" class="spin" />
              <RefreshCw v-else :size="13" />
              检查更新
            </button>
          </div>
          <div v-if="checkText" class="row-item" style="min-height:34px;">
            <span style="font-size:var(--fs-xs);" :style="{ color: checkText.ok ? 'var(--ok)' : 'var(--err)' }">
              {{ checkText.text }}
            </span>
            <button v-if="update?.available" type="button" class="btn btn-primary" style="height:22px;" @click="emit('open-update')">
              查看更新说明
            </button>
          </div>
        </div>

        <div class="sheet-foot">
          <button type="button" class="btn btn-primary" @click="emit('dismiss')">完成</button>
        </div>
      </div>
    </div>
  </Transition>

  <!-- 3. Software Update Release Notes & Download Progress Modal -->
  <Transition name="modal-fade">
    <div
      v-if="capabilities?.autoUpdate && showUpdate && update"
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="软件版本更新"
      @click.self="!installing && emit('dismiss')"
    >
      <div class="modal-sheet">
        <div class="sheet-head">
          <strong class="sheet-title">发现新版本 v{{ update.latest }}</strong>
          <button type="button" class="tb-icon-btn" :disabled="installing" @click="emit('dismiss')"><X :size="16" /></button>
        </div>

        <div style="display:flex;align-items:center;gap:8px;">
          <span class="chip-tag mono">v{{ update.current }}</span>
          <span style="color:var(--text-muted);">→</span>
          <span class="chip-tag tag-blue mono">v{{ update.latest }}</span>
          <span v-if="update.size" class="mono" style="margin-left:auto;font-size:var(--fs-xs);color:var(--text-muted);">
            约 {{ formatBytes(update.size) }}
          </span>
        </div>

        <div v-if="mainNotes" class="inset-card" style="padding:12px;max-height:220px;overflow-y:auto;font-size:var(--fs-xs);line-height:1.65;">
          <ul style="margin:0;padding-left:16px;display:flex;flex-direction:column;gap:6px;">
            <li v-for="(item, i) in mainNotes.items" :key="i">
              <template v-for="(seg, j) in item" :key="j">
                <strong v-if="seg.b">{{ seg.t }}</strong>
                <code v-else-if="seg.c" class="mono" style="padding:1px 5px;border-radius:4px;background:var(--well-bg);">{{ seg.t }}</code>
                <template v-else>{{ seg.t }}</template>
              </template>
            </li>
          </ul>
          <details v-for="sec in otherNotes" :key="sec.title" style="margin-top:10px;padding-top:8px;border-top:1px solid var(--hairline);">
            <summary style="cursor:pointer;color:var(--text-sec);">{{ sec.title || '更多说明' }}</summary>
            <ul style="margin:6px 0 0;padding-left:16px;display:flex;flex-direction:column;gap:5px;">
              <li v-for="(item, i) in sec.items" :key="i">
                <template v-for="(seg, j) in item" :key="j">
                  <strong v-if="seg.b">{{ seg.t }}</strong>
                  <code v-else-if="seg.c" class="mono">{{ seg.t }}</code>
                  <template v-else>{{ seg.t }}</template>
                </template>
              </li>
            </ul>
          </details>
        </div>

        <div v-if="installing" style="display:flex;flex-direction:column;gap:6px;">
          <div class="usage-bar"><span :style="{ '--bar-scale': (progressPct / 100).toFixed(2) }" /></div>
          <span class="mono" style="font-size:var(--fs-xs);color:var(--text-sec);">
            {{ progress && progress.total > 0 && progressPct >= 100 ? 'SHA-256 校验通过，正在重启…' : progress ? `正在下载更新包 ${progressPct}%` : '正在连接更新源…' }}
          </span>
        </div>

        <div v-if="updateError" class="smart-banner">
          <span style="font-size:var(--fs-xs);color:var(--err);">{{ updateError }}</span>
          <button type="button" class="btn" @click="emit('open-url', update.page)">前往 GitHub 下载</button>
        </div>
        <p v-else style="font-size:var(--fs-xs);color:var(--text-muted);">
          自动下载并核验 SHA-256 签名后无缝重启，已写入的系统与工具链代理不受影响。
        </p>

        <div class="sheet-foot">
          <button type="button" class="btn" :disabled="installing" @click="emit('later-update')">以后再说</button>
          <button type="button" class="btn btn-primary" :disabled="installing" @click="emit('install-update')">
            <LoaderCircle v-if="installing" :size="13" class="spin" />
            <Download v-else :size="13" />
            {{ installing ? '更新中…' : '立即校验并更新' }}
          </button>
        </div>
      </div>
    </div>
  </Transition>

  <!-- 4. Sandbox App Editor Sheet -->
  <Transition name="modal-fade">
    <div
      v-if="editor"
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="沙箱应用配置"
      @click.self="emit('dismiss')"
    >
      <form class="modal-sheet" @submit.prevent="emit('save-editor')">
        <div class="sheet-head">
          <strong class="sheet-title">沙箱应用注入设置</strong>
          <button type="button" class="tb-icon-btn" @click="emit('dismiss')"><X :size="16" /></button>
        </div>

        <div class="group-block">
          <label for="edAppName" style="font-size:var(--fs-xs);color:var(--text-sec);">应用显示名称</label>
          <input id="edAppName" v-model.trim="editor.Name" class="field-input" required :disabled="busy" />
        </div>

        <div class="group-block">
          <label for="edAppPath" style="font-size:var(--fs-xs);color:var(--text-sec);">可执行程序路径</label>
          <div style="display:flex;gap:6px;">
            <input id="edAppPath" v-model.trim="editor.Path" class="field-input mono" required :disabled="busy" />
            <button type="button" class="btn" :disabled="busy" @click="emit('pick-for-editor')">
              <FolderOpen :size="13" />浏览…
            </button>
          </div>
        </div>

        <div class="inset-card">
          <div class="row-item interactive-row" style="cursor:pointer;" @click="editor.Monitor = !editor.Monitor">
            <div class="row-copy">
              <strong>开启应用级实时流量统计与连接透视</strong>
              <small>通过本地透明转发记录上下行吞吐；退出 ProxyStudio 时转发会停止</small>
            </div>
            <button type="button" role="switch" class="ios-switch" :aria-checked="!!editor.Monitor" @click.stop="editor.Monitor = !editor.Monitor" />
          </div>
        </div>

        <div class="smart-banner info">
          <div style="display:flex;align-items:flex-start;gap:8px;font-size:var(--fs-xs);">
            <Sparkles :size="14" style="color:var(--accent);flex-shrink:0;margin-top:2px;" />
            <span>{{ kindText }}</span>
          </div>
        </div>

        <div class="group-block">
          <label for="edAppArgs" style="font-size:var(--fs-xs);color:var(--text-sec);">附加启动参数（可选）</label>
          <input id="edAppArgs" v-model="editor.Arguments" class="field-input mono" placeholder="通常留空即可，自动附带代理参数" :disabled="busy" />
        </div>

        <div class="sheet-foot">
          <button type="button" class="btn" @click="emit('dismiss')">取消</button>
          <button type="submit" class="btn btn-primary" :disabled="busy">保存配置</button>
        </div>
      </form>
    </div>
  </Transition>

  <!-- 5. Import From Running Programs Picker (ListRunningPrograms) -->
  <Transition name="modal-fade">
    <div
      v-if="runningPicker"
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="从正在运行的程序中添加"
      @click.self="emit('dismiss')"
    >
      <div class="modal-sheet wide">
        <div class="sheet-head">
          <strong class="sheet-title">选择正在运行的桌面程序</strong>
          <button type="button" class="tb-icon-btn" @click="emit('dismiss')"><X :size="16" /></button>
        </div>

        <div style="position:relative;">
          <Search :size="13" style="position:absolute;left:9px;top:7px;color:var(--text-muted);pointer-events:none;" />
          <input
            v-model="runningQuery"
            class="field-input"
            style="padding-left:28px;"
            placeholder="过滤进程名称、窗口标题或可执行路径…"
          />
        </div>

        <div v-if="filteredRunning.length" class="inset-card" style="max-height:290px;overflow-y:auto;">
          <div
            v-for="node in filteredRunning"
            :key="`${node.pid}-${node.birth}`"
            class="row-item"
          >
            <div class="row-lead">
              <span class="squircle sq-indigo">{{ node.name.slice(0, 1).toUpperCase() }}</span>
              <div class="row-copy">
                <strong>{{ node.name }} <span class="mono" style="font-size:var(--fs-xs);color:var(--text-muted);">PID {{ node.pid }}</span></strong>
                <small class="mono" :title="node.path">{{ node.title || node.path }}</small>
              </div>
            </div>
            <div class="row-trail">
              <button type="button" class="btn" :disabled="busy" @click="emit('import-running', node, false)">仅添加</button>
              <button type="button" class="btn btn-primary" :disabled="busy" @click="emit('import-running', node, true)">带代理重启</button>
            </div>
          </div>
        </div>
        <div v-else class="inset-card empty-state">
          <span>{{ working === 'running' ? '正在扫描系统活动进程…' : runningQuery ? `未找到匹配「${runningQuery}」的运行中程序` : '未检测到可导入的窗口程序' }}</span>
          <button v-if="runningQuery" type="button" class="btn" style="height:24px;" @click="runningQuery = ''">清空搜索</button>
        </div>
      </div>
    </div>
  </Transition>

  <!-- 6. Graceful Stop / Restart & Force-Kill Escalation Confirmation (processPlan) -->
  <Transition name="modal-fade">
    <div
      v-if="processPlan"
      class="modal-backdrop"
      role="alertdialog"
      aria-modal="true"
      aria-label="进程退出与重启确认"
      @click.self="emit('dismiss')"
    >
      <div class="modal-sheet">
        <div class="sheet-head">
          <strong class="sheet-title">
            {{ processPlan.force ? '应用未响应，是否强制终止进程树？' : processPlan.preview.action === 'restart' ? `带代理无缝重启 ${processPlan.preview.name}？` : `停止沙箱应用 ${processPlan.preview.name}？` }}
          </strong>
        </div>

        <p style="font-size:var(--fs-xs);color:var(--text-sec);line-height:1.55;">
          {{ processPlan.force ? '强制结束将立即终止主进程及子进程，未保存的文档可能丢失。' : processPlan.preview.action === 'restart' ? '将先发送正常关闭信号，待旧实例完全退出后自动注入代理参数与环境变量重新拉起。请确认已保存工作。' : '将向应用发送正常关闭信号，请确认已保存未提交内容。' }}
        </p>

        <p v-if="processPlan.message" style="font-size:var(--fs-xs);color:var(--warn);">
          {{ processPlan.message }}
        </p>

        <div class="inset-card" style="max-height:160px;overflow-y:auto;">
          <div class="row-item" style="min-height:30px;background:var(--well-bg);">
            <span style="font-size:var(--fs-xs);color:var(--text-muted);">受影响的进程树节点 ({{ processPlan.preview.nodes.length }})</span>
          </div>
          <div
            v-for="n in processPlan.preview.nodes"
            :key="`${n.pid}-${n.birth}`"
            class="row-item"
            style="min-height:32px;padding:4px 12px;"
          >
            <span class="mono" style="font-size:var(--fs-xs);color:var(--text-sec);">PID {{ n.pid }}</span>
            <span class="mono" style="font-size:var(--fs-xs);">{{ n.name }}</span>
          </div>
        </div>

        <div class="sheet-foot">
          <button type="button" class="btn" :disabled="busy" @click="emit('dismiss')">取消</button>
          <button
            type="button"
            class="btn"
            :class="processPlan.force ? 'btn-danger' : 'btn-primary'"
            :disabled="busy"
            @click="emit('execute-plan')"
          >
            <LoaderCircle v-if="working === 'plan'" :size="13" class="spin" />
            {{ working === 'plan' ? '等待进程退出…' : processPlan.force ? '强制终止进程树' : '确认执行' }}
          </button>
        </div>
      </div>
    </div>
  </Transition>

  <!-- 7. Remove Sandbox App Confirmation -->
  <Transition name="modal-fade">
    <div
      v-if="confirmDelete"
      class="modal-backdrop"
      role="alertdialog"
      aria-modal="true"
      @click.self="emit('dismiss')"
    >
      <div class="modal-sheet">
        <strong class="sheet-title">从沙箱列表移除 {{ confirmDelete.Name }}？</strong>
        <p style="font-size:var(--fs-xs);color:var(--text-sec);">仅移除沙箱快捷配置，不会卸载或改动原应用程序文件。</p>
        <div class="sheet-foot">
          <button type="button" class="btn" @click="emit('dismiss')">取消</button>
          <button type="button" class="btn btn-danger" :disabled="busy" @click="emit('delete-app')">确认移除</button>
        </div>
      </div>
    </div>
  </Transition>

  <!-- 8. Snapshot Restore Confirmation -->
  <Transition name="modal-fade">
    <div
      v-if="confirmRestore"
      class="modal-backdrop"
      role="alertdialog"
      aria-modal="true"
      aria-label="恢复快照确认"
      @click.self="emit('dismiss')"
    >
      <div class="modal-sheet">
        <strong class="sheet-title">{{ confirmRestore.undo ? '撤销刚才的代理变更？' : '还原到此配置快照？' }}</strong>
        <p style="font-size:var(--fs-xs);color:var(--text-sec);line-height:1.55;">
          即将恢复备份 <code class="mono">{{ confirmRestore.snapshot.id }}</code>（目标环境：<strong>{{ snapshotTargetText }}</strong>）。恢复前会校验文件锁与目录锚点完整性。
        </p>
        <div class="sheet-foot">
          <button type="button" class="btn" :disabled="busy" @click="emit('dismiss')">取消</button>
          <button type="button" class="btn btn-primary" :disabled="busy" @click="emit('execute-restore')">
            <LoaderCircle v-if="working === 'restore'" :size="13" class="spin" />
            确认还原
          </button>
        </div>
      </div>
    </div>
  </Transition>

  <!-- 9. Contextual Troubleshooting Quick Guide Sheet (?) -->
  <Transition name="modal-fade">
    <div
      v-if="showGuideModal"
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="场景化代理排障速查"
      @click.self="emit('close-guide')"
    >
      <div class="modal-sheet wide">
        <div class="sheet-head">
          <strong class="sheet-title">场景化排障锦囊</strong>
          <button type="button" class="tb-icon-btn" @click="emit('close-guide')"><X :size="16" /></button>
        </div>

        <div style="position:relative;">
          <Search :size="13" style="position:absolute;left:9px;top:7px;color:var(--text-muted);pointer-events:none;" />
          <input
            v-model="guideQuery"
            class="field-input"
            style="padding-left:28px;"
            placeholder="搜索症状：终端不生效、Antigravity 登录、Git SSH 22 超时、CA 证书报错、断网恢复…"
          />
        </div>

        <div v-if="filteredGuides.length" style="display:flex;flex-direction:column;gap:8px;max-height:360px;overflow-y:auto;">
          <div v-for="g in filteredGuides" :key="g.id" class="inset-card" style="padding:10px 12px;display:flex;flex-direction:column;gap:6px;">
            <strong style="font-size:var(--fs-sm);">{{ g.title }}</strong>
            <span style="font-size:var(--fs-xs);color:var(--text-sec);">{{ g.summary }}</span>
            <ul style="margin:0;padding-left:16px;font-size:var(--fs-xs);color:var(--text);line-height:1.6;display:flex;flex-direction:column;gap:3px;">
              <li v-for="(b, bi) in g.bullets" :key="bi">{{ b }}</li>
            </ul>
            <div v-if="g.quickCmd" style="display:flex;align-items:center;justify-content:space-between;gap:8px;padding-top:4px;">
              <code class="mono" style="font-size:var(--fs-xs);color:var(--accent);">{{ g.quickCmd }}</code>
              <button type="button" class="btn" style="height:22px;padding:0 8px;" @click="emit('copy-text', g.quickCmd!, '已复制排障诊断命令')">
                <Copy :size="11" />复制命令
              </button>
            </div>
          </div>
        </div>
        <div v-else class="inset-card empty-state">
          <span>未找到包含「{{ guideQuery }}」的排障指南</span>
        </div>
      </div>
    </div>
  </Transition>
</template>
