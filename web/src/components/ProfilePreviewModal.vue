<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import BaseModal from '@/components/BaseModal.vue'
import ProfileDiffSummary from '@/components/ProfileDiffSummary.vue'
import { api, errorMessage, isAbortError, jsonRequest } from '@/services/api'
import { t } from '@/services/i18n'
import type { ProfileItem, ProfilePreview, ProfilePreviewStep } from '@/types/api'

const props = defineProps<{ profile: ProfileItem | null }>()
const emit = defineEmits<{ close: []; applied: []; edit: [step: ProfilePreviewStep] }>()
const preview = shallowRef<ProfilePreview | null>(null)
const loading = ref(false), applying = ref(false), error = ref('')
let request: AbortController | undefined

const stages: Record<string, string> = {
  read: '读取订阅原文', enhance: '执行覆写', compose: '合成运行参数',
  active: '读取当前运行配置', compare: '比较配置', validate: 'Mihomo 配置校验',
}
const kinds = {
  rules: '规则增强', proxies: '节点增强', groups: '代理组增强', override: 'YAML 覆写', script: 'JS 脚本',
} as const
const diagnosticFields: ReadonlyArray<readonly [RegExp, string]> = [
  [/\brules(?:\[\d+\]|\s*:)|\bunsupported rule type\b/i, 'rules'],
  [/\bproxy[- ]groups?\b/i, 'proxy-groups'],
  [/\brule[- ]providers?\b/i, 'rule-providers'],
  [/\bdns\b|\bnameserver(?:-policy)?\b/i, 'dns'],
]
const validationFields = computed(() => {
  const result = preview.value
  if (result?.problemStage !== 'validate' || !result.problem) return []
  const diagnostic = result.problem
  return diagnosticFields.flatMap(([pattern, field]) => pattern.test(diagnostic) ? [field] : [])
})

function affectsValidation(step: ProfilePreviewStep) {
  return step.changes?.some(change => validationFields.value.includes(change.field))
}

async function load() {
  request?.abort()
  preview.value = null
  error.value = ''
  const profile = props.profile
  if (!profile) {
    loading.value = false
    return
  }
  const current = new AbortController()
  request = current
  loading.value = true
  try {
    const data = await api<ProfilePreview>(`/api/profiles/${profile.id}/preview`, { method: 'POST', signal: current.signal })
    if (!current.signal.aborted) preview.value = data
  } catch (cause) {
    if (!current.signal.aborted && !isAbortError(cause)) error.value = errorMessage(cause)
  } finally {
    if (request === current) {
      loading.value = false
      request = undefined
    }
  }
}

watch(() => props.profile?.id, load)
onBeforeUnmount(() => request?.abort())

async function apply() {
  const profile = props.profile
  const reviewed = preview.value
  if (!profile || !reviewed?.id || applying.value) return
  applying.value = true
  error.value = ''
  try {
    await api(`/api/profiles/${profile.id}/apply-preview`, jsonRequest('POST', { id: reviewed.id }))
    emit('applied')
  } catch (cause) {
    error.value = errorMessage(cause)
    preview.value = { ...reviewed, id: undefined }
  } finally {
    applying.value = false
  }
}
</script>

<template>
  <BaseModal :open="Boolean(profile)" :title="t('预览并应用配置')" :closable="!applying" card-class="profile-preview-modal" @close="emit('close')">
    <p v-if="loading" role="status" class="muted">{{ t('正在合成并校验候选配置…') }}</p>
    <div v-if="preview" class="profile-preview-content">
      <div class="preview-pair">
        <div><span class="hint">{{ t('当前运行配置') }}</span><strong>{{ preview.activeName || preview.activePath || t('当前内核配置') }}</strong></div>
        <div><span class="hint">{{ t('候选配置') }}</span><strong>{{ preview.name }}</strong></div>
      </div>
      <p v-if="preview.problem" role="alert" class="preview-error">
        <strong>{{ t(stages[preview.problemStage || ''] || '操作失败') }}</strong>
        <span>{{ t(preview.problem) }}</span>
      </p>
      <p v-if="validationFields.length" class="hint">
        {{ t('诊断涉及的字段') }} · <code>{{ validationFields.join(', ') }}</code>
      </p>
      <template v-if="preview.candidate">
        <template v-if="preview.problemStage !== 'compare'">
          <h4>{{ t('关键字段差异') }}</h4>
          <ProfileDiffSummary :changes="preview.changes" />
        </template>
        <details>
          <summary>{{ t('完整候选 YAML') }}</summary>
          <pre class="preview-yaml"><code>{{ preview.candidate }}</code></pre>
        </details>
      </template>
      <template v-if="preview.steps?.length">
        <h4>{{ t('覆写执行顺序') }}</h4>
        <details v-for="step in preview.steps" :key="`${step.scope}:${step.kind}`" :open="Boolean(step.error || affectsValidation(step))" class="preview-step">
          <summary>
            {{ t(step.scope === 'global' ? '全局' : '单订阅') }} · {{ t(kinds[step.kind]) }} · <code>{{ step.source }}</code>
          </summary>
          <p v-if="step.error" class="preview-error">
            {{ t(step.error) }}<span v-if="step.line"> · {{ t('第 {line} 行', { line: step.line }) }}</span>
          </p>
          <template v-else>
            <p v-if="affectsValidation(step)" class="hint">{{ t('此步骤修改了诊断涉及的字段') }}</p>
            <ProfileDiffSummary :changes="step.changes" />
          </template>
          <ul v-if="step.logs?.length" class="preview-logs">
            <li v-for="(line, index) in step.logs" :key="index">
              <code>{{ line.level }}<template v-if="line.line"> · {{ t('第 {line} 行', { line: line.line }) }}</template></code>
              <span>{{ line.message }}</span>
            </li>
          </ul>
          <button v-if="(step.error || affectsValidation(step)) && (step.scope === 'profile' || step.source.startsWith('_global.'))"
            type="button" class="ghost small" :disabled="applying" @click="emit('edit', step)">{{ t('编辑覆写步骤') }}</button>
        </details>
      </template>
      <p v-if="preview.validation?.ok" class="hint">{{ t('Mihomo 校验通过 · {duration} ms', { duration: preview.validation.durationMs }) }}</p>
    </div>
    <p v-if="error" role="alert" class="preview-error">{{ t(error) }}</p>
    <div class="actions preview-actions">
      <button class="ghost small" :disabled="applying" @click="emit('close')">{{ t('取消') }}</button>
      <button class="ghost small" :disabled="loading || applying" @click="load">{{ t('重新预览') }}</button>
      <button class="small" :disabled="!preview?.id || applying || loading" @click="apply">
        {{ applying ? t('应用中…') : t('确认应用候选配置') }}
      </button>
    </div>
  </BaseModal>
</template>

<style scoped>
:global(.modal-card.profile-preview-modal) { width: min(760px, calc(100vw - 32px)); }
.profile-preview-content { display: grid; gap: 10px; }
.profile-preview-content h4, .profile-preview-content p { margin: 0; }
.preview-pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
.preview-pair > div { display: grid; gap: 4px; padding: 10px; border: 1px solid var(--line); border-radius: 8px; overflow-wrap: anywhere; }
.preview-step { border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; overflow-wrap: anywhere; }
.preview-step summary, .profile-preview-content summary { cursor: pointer; }
.preview-step[open] > summary { margin-bottom: 8px; }
.preview-error { display: grid; gap: 4px; color: var(--bad); white-space: pre-wrap; overflow-wrap: anywhere; }
.preview-logs { list-style: none; padding: 0; margin: 8px 0; }
.preview-logs li { display: grid; grid-template-columns: minmax(6rem, auto) minmax(0, 1fr); padding: 4px 0; column-gap: 8px; }
.preview-yaml { max-height: 300px; padding: 10px; overflow: auto; background: var(--surface-inset); border-radius: 8px; }
.preview-actions { margin-top: 16px; justify-content: flex-end; }
</style>
