<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, shallowRef, watch } from 'vue'
import BaseModal from '@/components/BaseModal.vue'
import { api, errorMessage, isAbortError, jsonRequest } from '@/services/api'
import { t } from '@/services/i18n'
import { readVergeDirectory, type VergeDirectory } from '@/services/verge-directory'

type Issue = { message: string; field?: string }
type Step = { uid: string; name: string; path: string; scope: 'profile' | 'global' | 'manager'; kind: string }
type Entry = {
  uid: string; name: string; type: 'remote' | 'local'; path?: string; sourceCurrent: boolean
  autoUpdate: boolean; intervalMinutes: number; autoApply: boolean; userAgent?: string; hasSnapshot: boolean
  action: 'add' | 'reuse' | 'revision' | 'blocked'; existingName?: string; nameConflict: boolean
  effectiveSteps: Step[]; warnings?: Issue[]; errors?: Issue[]; changes?: string[]; globalConflicts?: string[]
}
type Preview = { revision: string; entries: Entry[]; managerGlobal: string[]; managerDnsOverride: boolean }
type ImportResult = { added: number; reused: number; skipped: number; names: string[] }

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const directory = shallowRef<VergeDirectory | null>(null)
const preview = shallowRef<Preview | null>(null)
const result = shallowRef<ImportResult | null>(null)
const selections = reactive(new Map<string, { selected: boolean; name: string }>())
const loading = ref(false), saving = ref(false), confirmed = ref(false), error = ref('')
let controller: AbortController | undefined
let readGeneration = 0

const kindLabels: Record<string, string> = {
  rules: '规则增强', proxies: '节点增强', groups: '代理组增强', override: 'YAML 覆写', script: 'JS 脚本',
}
const changeLabels: Record<string, string> = {
  name: '名称', url: '订阅来源', option: '更新设置', profile: '订阅原文', extensions: '覆写链',
}
const scopeLabels = { profile: '单订阅', global: '全局', manager: 'Manager 全局' } as const
const selected = computed(() => preview.value?.entries.filter(entry => selections.get(entry.uid)?.selected) ?? [])
const needsConfirmation = computed(() => selected.value.some(entry => entry.action === 'revision' || entry.globalConflicts?.length))
const canSave = computed(() => selected.value.length > 0 && !loading.value && !saving.value &&
  (!needsConfirmation.value || confirmed.value) &&
  selected.value.every(entry => entry.action === 'reuse' || selections.get(entry.uid)?.name.trim()))

function reset() {
  readGeneration++
  controller?.abort()
  controller = undefined
  directory.value = null
  preview.value = null
  result.value = null
  selections.clear()
  confirmed.value = false
  loading.value = false
  error.value = ''
}

watch(() => props.open, (open) => { if (!open) reset() })
onBeforeUnmount(reset)

async function inspect(event: Event) {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files ?? [])
  input.value = ''
  if (!files.length) return
  reset()
  loading.value = true
  const generation = readGeneration
  const request = new AbortController()
  controller = request
  try {
    const source = await readVergeDirectory(files)
    if (generation !== readGeneration) return
    const data = await api<Preview>('/api/profiles/verge/preview', {
      ...jsonRequest('POST', source), signal: request.signal,
    })
    if (generation !== readGeneration) return
    for (const entry of data.entries) {
      const selected = entry.action === 'reuse' || (entry.action === 'add' && !entry.nameConflict)
      selections.set(entry.uid, { selected, name: entry.nameConflict ? '' : entry.name })
    }
    directory.value = source
    preview.value = data
  } catch (cause) {
    if (generation === readGeneration && !isAbortError(cause)) error.value = errorMessage(cause)
  } finally {
    if (generation === readGeneration) loading.value = false
  }
}

function select(uid: string, event: Event) {
  const choice = selections.get(uid)
  if (!choice) return
  choice.selected = (event.target as HTMLInputElement).checked
  confirmed.value = false
}

function rename(uid: string, event: Event) {
  const choice = selections.get(uid)
  if (choice) choice.name = (event.target as HTMLInputElement).value
}

async function save() {
  if (!canSave.value || !directory.value || !preview.value) return
  saving.value = true
  error.value = ''
  const choices = selected.value.map(({ uid }) => ({ uid, name: selections.get(uid)?.name }))
  try {
    result.value = await api<ImportResult>('/api/profiles/verge/import', jsonRequest('POST', {
      ...directory.value, revision: preview.value.revision, choices, confirm: confirmed.value,
    }))
    directory.value = null
    preview.value = null
    selections.clear()
    emit('saved')
  } catch (cause) {
    error.value = errorMessage(cause)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <BaseModal :open="open" :title="t('从 Verge 迁移')" :closable="!saving" card-class="verge-import-modal" @close="emit('close')">
    <template v-if="result">
      <p role="status">{{ t('新增 {added}，复用 {reused}，跳过 {skipped}', result) }}</p>
      <ul v-if="result.names.length" class="verge-names">
        <li v-for="name in result.names" :key="name">{{ name }}</li>
      </ul>
      <p class="muted">{{ t('在配置列表中确认启用待启用的订阅。') }}</p>
    </template>
    <template v-else>
      <div class="field">
        <label for="verge-directory">{{ t('选择 Verge 配置目录') }}</label>
        <input id="verge-directory" type="file" webkitdirectory multiple :disabled="saving" @change="inspect">
        <span class="hint">{{ t('选择包含 profiles.yaml 和 profiles 子目录的文件夹。已验证 Verge 2.5.10 目录结构。') }}</span>
      </div>
      <p v-if="loading" role="status" class="muted">{{ t('正在预检目录…') }}</p>
      <template v-if="preview">
        <p class="hint">{{ t('导入的全局覆写只绑定所选迁移订阅，启用该订阅时执行。') }}</p>
        <p v-if="preview.managerGlobal.length" class="hint">
          {{ t('Manager 已有全局增强') }} · {{ preview.managerGlobal.map(kind => t(kindLabels[kind] ?? kind)).join(' / ') }}
        </p>
        <p v-if="preview.managerDnsOverride" class="hint">{{ t('Manager 的 DNS 覆写已开启，应用时会合并这些 DNS 设置。') }}</p>
        <div class="verge-entries">
          <article v-for="entry in preview.entries" :key="entry.uid" class="verge-entry">
            <header>
              <label class="verge-check">
                <input type="checkbox" :checked="selections.get(entry.uid)?.selected"
                  :disabled="entry.action === 'blocked' || saving" @change="select(entry.uid, $event)">
                <strong>{{ entry.name }}</strong>
              </label>
              <span v-if="entry.sourceCurrent" class="tag">{{ t('源目录当前订阅') }}</span>
            </header>
            <div class="hint">
              {{ t(entry.type === 'remote' ? '远程订阅' : '本地配置') }}<span v-if="entry.path"> · {{ entry.path }}</span>
            </div>
            <div v-if="entry.type === 'remote'" class="hint">
              {{ entry.autoUpdate ? t('自动更新 · {minutes} 分钟', { minutes: entry.intervalMinutes }) : t('自动更新关闭') }}
              <span v-if="!entry.autoUpdate && entry.intervalMinutes"> · {{ t('{minutes} 分钟', { minutes: entry.intervalMinutes }) }}</span>
              · {{ t('自动应用关闭') }}
              <span> · User-Agent {{ entry.userAgent || t('默认') }}</span>
            </div>
            <div v-if="entry.action === 'reuse'" class="hint">{{ t('复用现有订阅 {name}', { name: entry.existingName }) }}</div>
            <div v-if="entry.nameConflict && !selections.get(entry.uid)?.selected" class="hint">{{ t('同名，请填写新名称') }}</div>
            <div v-if="entry.action === 'revision'" class="hint">
              {{ t('来源有更新，保留旧版并新增一份。') }}
              <span v-if="entry.changes?.length"> · {{ entry.changes.map(key => t(changeLabels[key] ?? key)).join(' / ') }}</span>
            </div>
            <label v-if="selections.get(entry.uid)?.selected && entry.action !== 'reuse'" class="field">
              <span>{{ t('导入后的名称') }}</span>
              <input :value="selections.get(entry.uid)?.name" :disabled="saving"
                :placeholder="entry.nameConflict ? t('同名，请填写新名称') : ''" @input="rename(entry.uid, $event)">
              <span v-if="selections.get(entry.uid)?.name !== entry.name" class="hint">{{ t('脚本会收到导入后的订阅名称。') }}</span>
            </label>
            <div v-if="entry.effectiveSteps.length">
              <div class="hint">{{ t('覆写执行顺序') }}</div>
              <ol class="verge-steps">
                <li v-for="step in entry.effectiveSteps" :key="`${step.scope}:${step.uid}`">
                  {{ t(scopeLabels[step.scope]) }} · {{ t(kindLabels[step.kind] ?? step.kind) }}
                  <span class="mono">{{ step.path }}</span>
                </li>
              </ol>
            </div>
            <p v-if="entry.globalConflicts?.length" class="hint">
              {{ t('在该订阅中使用 Verge 覆写替换同类 Manager 全局增强。') }}
              {{ entry.globalConflicts.map(kind => t(kindLabels[kind] ?? kind)).join(' / ') }}
            </p>
            <ul v-if="entry.errors?.length || entry.warnings?.length" class="verge-issues">
              <li v-for="(issue, index) in entry.errors" :key="`error-${index}`" class="verge-error">
                {{ t(issue.message) }}<span v-if="issue.field"> · {{ issue.field }}</span>
              </li>
              <li v-for="(issue, index) in entry.warnings" :key="`warn-${index}`" class="hint">
                {{ t(issue.message) }}<span v-if="issue.field"> · {{ issue.field }}</span>
              </li>
            </ul>
          </article>
        </div>
        <label v-if="needsConfirmation" class="verge-check">
          <input v-model="confirmed" type="checkbox" :disabled="saving">{{ t('确认导入所选版本，以及在迁移订阅中使用列出的覆写。') }}
        </label>
      </template>
    </template>
    <p v-if="error" role="alert" class="verge-error">{{ t(error) }}</p>
    <div class="actions verge-actions">
      <button class="ghost small" :disabled="saving" @click="emit('close')">{{ result ? t('关闭') : t('取消') }}</button>
      <button v-if="preview" class="small" :disabled="!canSave" @click="save">
        {{ saving ? t('处理中…') : t('确认导入') }}
      </button>
    </div>
  </BaseModal>
</template>

<style scoped>
:global(.modal-card.verge-import-modal) { width: min(720px, calc(100vw - 32px)); }
.verge-entries { display: grid; gap: 10px; margin: 12px 0; }
.verge-entry { display: grid; min-width: 0; gap: 8px; padding: 12px; border: 1px solid var(--line); border-radius: 10px; overflow-wrap: anywhere; }
.verge-entry header, .verge-check { display: flex; align-items: center; gap: 8px; }
.verge-entry header { flex-wrap: wrap; }
.verge-check input { width: auto; flex: none; }
.verge-steps, .verge-issues, .verge-names { margin: 4px 0 0; padding-inline-start: 22px; }
.verge-steps li + li, .verge-issues li + li { margin-top: 4px; }
.verge-error { color: var(--bad); }
.verge-actions { margin-top: 16px; justify-content: flex-end; }
</style>
