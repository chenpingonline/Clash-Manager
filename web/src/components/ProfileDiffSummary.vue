<script setup lang="ts">
import type { ProfileFieldDiff } from '@/types/api'
import { t } from '@/services/i18n'

defineProps<{ changes?: ProfileFieldDiff[] }>()

const categories = [
  { key: 'added', count: 'addedCount', label: '新增' },
  { key: 'removed', count: 'removedCount', label: '删除' },
  { key: 'modified', count: 'modifiedCount', label: '修改' },
] as const
</script>

<template>
  <p v-if="!changes?.length" class="hint">{{ t('四组关键字段一致') }}</p>
  <div v-else class="profile-diffs">
    <details v-for="diff in changes" :key="diff.field" class="profile-diff">
      <summary>
        <code>{{ diff.field }}</code>
        <span v-for="category in categories.filter(item => diff[item.count])" :key="category.key">
          {{ t(category.label) }} {{ diff[category.count] }}
        </span>
        <span v-if="diff.orderChanged">{{ t('顺序变化') }}</span>
      </summary>
      <div v-for="category in categories.filter(item => diff[item.count])" :key="category.key" class="diff-items">
        <strong>{{ t(category.label) }}</strong>
        <ul>
          <li v-for="(entry, index) in diff[category.key]" :key="index"><code>{{ entry }}</code></li>
        </ul>
        <p v-if="diff[category.count] > diff[category.key].length" class="hint">
          {{ t('另有 {count} 条，请查看完整配置。', { count: diff[category.count] - diff[category.key].length }) }}
        </p>
      </div>
    </details>
  </div>
</template>

<style scoped>
.profile-diffs { display: grid; gap: 6px; }
.profile-diff { padding: 8px 10px; border: 1px solid var(--line); border-radius: 8px; }
.profile-diff summary { cursor: pointer; overflow-wrap: anywhere; }
.profile-diff summary span { margin-inline-start: 10px; color: var(--muted); }
.diff-items { margin: 8px 0; }
.diff-items ul { margin: 4px 0; padding-inline-start: 20px; overflow-wrap: anywhere; }
</style>
