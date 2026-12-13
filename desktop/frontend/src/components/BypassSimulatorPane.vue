<script setup lang="ts">
import { computed, ref } from 'vue';
import { CheckCircle2, Copy, Plus, Search, Shield, Trash2 } from 'lucide-vue-next';
import { flattenBypassRules, simulateBypassRoute } from '../studio/recipes';
import type { BypassGroup } from '../studio/types';

const props = defineProps<{
  groups: BypassGroup[];
  proxyOn: boolean;
  httpEndpoint: string;
}>();

const emit = defineEmits<{
  (e: 'toggle-group', id: string): void;
  (e: 'add-rules', groupId: string, rules: string[]): void;
  (e: 'remove-rule', groupId: string, rule: string): void;
  (e: 'copy-text', text: string, label: string): void;
}>();

const testUrl = ref('https://gitlab.company.cn/platform/gateway.git');
const selectedGroupId = ref(props.groups[0]?.id ?? 'corp');
const ruleFilter = ref('');
const ruleInput = ref('');
const showBatchPaste = ref(false);
const batchText = ref('');

const selectedGroup = computed<BypassGroup>(
  () => props.groups.find(g => g.id === selectedGroupId.value) ?? props.groups[0],
);

const filteredRules = computed(() => {
  const kw = ruleFilter.value.trim().toLowerCase();
  const list = selectedGroup.value?.rules ?? [];
  return kw ? list.filter(r => r.toLowerCase().includes(kw)) : list;
});

const sim = computed(() =>
  simulateBypassRoute(testUrl.value, props.groups, props.proxyOn, props.httpEndpoint),
);

const synthesizedNoProxy = computed(() => flattenBypassRules(props.groups).join(','));

function submitSingleRule() {
  const tokens = ruleInput.value
    .split(/[\s,;]+/)
    .map(s => s.trim())
    .filter(Boolean);
  if (!tokens.length || !selectedGroup.value) return;
  emit('add-rules', selectedGroup.value.id, tokens);
  ruleInput.value = '';
}

function submitBatchRules() {
  const tokens = batchText.value
    .split(/[\r\n,;]+/)
    .map(s => s.trim())
    .filter(s => s && !s.startsWith('#'));
  if (tokens.length && selectedGroup.value) {
    emit('add-rules', selectedGroup.value.id, tokens);
  }
  batchText.value = '';
  showBatchPaste.value = false;
}

function onGroupKeydown(e: KeyboardEvent) {
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
  e.preventDefault();
  const idx = Math.max(0, props.groups.findIndex(g => g.id === selectedGroup.value.id));
  const next = props.groups[(idx + (e.key === 'ArrowDown' ? 1 : -1) + props.groups.length) % props.groups.length];
  if (next) selectedGroupId.value = next.id;
}
</script>

<template>
  <div style="display:flex;flex-direction:column;flex:1;min-height:0;">
    <!-- Wide Two-Row Routing Decision Simulator (prevents long Git URL truncation!) -->
    <div style="padding:10px 14px;background:var(--inspector-bg);border-bottom:1px solid var(--hairline);display:flex;flex-direction:column;gap:7px;">
      <div style="display:flex;align-items:center;gap:8px;">
        <label for="routeSimInput" style="font-size:var(--fs-xs);font-weight:600;color:var(--text-sec);white-space:nowrap;">
          路由决策仿真:
        </label>
        <input
          id="routeSimInput"
          v-model="testUrl"
          class="field-input mono"
          style="flex:1;"
          placeholder="输入完整仓库 URL、SSH 地址 git@host:repo 或 IP 网段测试走向…"
        />
        <span class="chip-tag mono" :class="sim.direct ? 'tag-blue' : 'tag-ok'">
          <CheckCircle2 :size="12" />
          {{ sim.direct ? `DIRECT 直连 · ${sim.reason}` : sim.reason }}
        </span>
      </div>

      <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;font-size:var(--fs-xs);color:var(--text-muted);">
        <span>快捷测试样例:</span>
        <button type="button" class="btn" style="height:22px;padding:0 8px;" @click="testUrl = 'https://gitlab.company.cn/platform/gateway.git'">
          内网 GitLab
        </button>
        <button type="button" class="btn" style="height:22px;padding:0 8px;" @click="testUrl = 'http://orb.local:3000/api/health'">
          OrbStack 容器
        </button>
        <button type="button" class="btn" style="height:22px;padding:0 8px;" @click="testUrl = 'http://192.168.1.20:8080'">
          局域网 192.168.x
        </button>
        <button type="button" class="btn" style="height:22px;padding:0 8px;" @click="testUrl = 'https://api.anthropic.com/v1/messages'">
          Claude API
        </button>
      </div>
    </div>

    <div class="hsplit master-narrow">
      <div
        class="pane-scroll"
        tabindex="0"
        aria-label="直连白名单规则组列表"
        @keydown="onGroupKeydown"
      >
        <div class="group-header">
          <span class="group-header-title">直连白名单规则集</span>
          <span class="chip-tag mono">{{ flattenBypassRules(groups).length }} 条生效</span>
        </div>

        <div class="inset-card">
          <div
            v-for="g in groups"
            :key="g.id"
            class="row-item interactive-row"
            :class="{ selected: selectedGroup.id === g.id }"
            style="cursor:pointer;"
            @click="selectedGroupId = g.id"
          >
            <div class="row-lead">
              <span class="squircle" :class="`sq-${g.tone}`"><Shield :size="15" /></span>
              <div class="row-copy">
                <strong>{{ g.name }}</strong>
                <small>{{ g.rules.length }} 条域名 / CIDR</small>
              </div>
            </div>
            <button
              type="button"
              role="switch"
              class="ios-switch"
              :aria-checked="g.enabled"
              :aria-label="`切换 ${g.name}`"
              @click.stop="emit('toggle-group', g.id)"
            />
          </div>
        </div>
      </div>

      <div class="split-divider" />

      <aside class="pane-inspector" aria-label="白名单规则条目管理器">
        <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;">
          <div style="min-width:0;">
            <strong style="font-size:var(--fs-sm);display:block;">{{ selectedGroup.name }}</strong>
            <span style="font-size:var(--fs-xs);color:var(--text-muted);">{{ selectedGroup.description }}</span>
          </div>
          <button type="button" class="btn" style="height:24px;" @click="showBatchPaste = !showBatchPaste">
            {{ showBatchPaste ? '收起批量导入' : '批量粘贴导入' }}
          </button>
        </div>

        <form v-if="!showBatchPaste" style="display:flex;gap:6px;" @submit.prevent="submitSingleRule">
          <input
            v-model="ruleInput"
            class="field-input mono"
            placeholder="输入泛域名 *.internal、完整域名或逗号分隔多条规则…"
          />
          <button type="submit" class="btn btn-primary"><Plus :size="13" />添加</button>
        </form>

        <div v-else class="inset-card" style="padding:10px;display:flex;flex-direction:column;gap:8px;">
          <textarea
            v-model="batchText"
            class="field-input mono"
            style="height:72px;padding:7px 9px;resize:vertical;"
            placeholder="每行或逗号分隔一条域名 / 网段，例如：&#10;*.corp.example.com&#10;harbor.internal.cn"
          />
          <div style="display:flex;justify-content:flex-end;gap:6px;">
            <button type="button" class="btn" @click="showBatchPaste = false">取消</button>
            <button type="button" class="btn btn-primary" @click="submitBatchRules">确认批量导入</button>
          </div>
        </div>

        <div style="position:relative;">
          <Search :size="13" style="position:absolute;left:9px;top:7px;color:var(--text-muted);pointer-events:none;" />
          <input
            v-model="ruleFilter"
            class="field-input"
            style="padding-left:28px;"
            placeholder="在当前分组中过滤规则…"
          />
        </div>

        <div v-if="filteredRules.length" class="inset-card" style="max-height:210px;overflow-y:auto;">
          <div
            v-for="r in filteredRules"
            :key="r"
            class="row-item"
            style="min-height:33px;padding:4px 10px;"
          >
            <span class="mono" style="font-size:var(--fs-xs);">{{ r }}</span>
            <button
              type="button"
              class="tb-icon-btn"
              style="width:24px;height:24px;"
              :aria-label="`移除 ${r}`"
              @click="emit('remove-rule', selectedGroup.id, r)"
            >
              <Trash2 :size="12" />
            </button>
          </div>
        </div>
        <div v-else class="inset-card empty-state" style="padding:18px 12px;">
          <span>{{ ruleFilter ? `未找到包含「${ruleFilter}」的规则` : '当前分组暂无规则' }}</span>
          <button v-if="ruleFilter" type="button" class="btn" style="height:24px;" @click="ruleFilter = ''">清空过滤</button>
        </div>

        <div class="group-header" style="margin-top:auto;">
          <span>自动合成 NO_PROXY（单击代码块复制）</span>
          <button type="button" class="btn" style="height:22px;padding:0 7px;" @click="emit('copy-text', synthesizedNoProxy, '已复制完整 NO_PROXY 列表')">
            <Copy :size="11" />复制
          </button>
        </div>
        <pre
          class="code-pane selectable"
          style="max-height:78px;"
          @click="emit('copy-text', synthesizedNoProxy, '已复制完整 NO_PROXY 列表')"
        >{{ synthesizedNoProxy }}</pre>
      </aside>
    </div>
  </div>
</template>
