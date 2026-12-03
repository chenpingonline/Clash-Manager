<script setup lang="ts">
import { countLabel, t } from '@/services/i18n'

import { computed, onMounted, ref } from 'vue'
import { Search } from 'lucide-vue-next'
import AsyncState from '@/components/AsyncState.vue'
import { api, errorMessage } from '@/services/api'
import { formatBytes } from '@/services/format'
import { notify } from '@/services/toast'
import type { ConnectionItem, ConnectionsResponse } from '@/types/api'

const loading = ref(true)
const error = ref('')
const data = ref<ConnectionsResponse>({})
const items = computed(() => data.value.connections || [])

const query = ref('')
const searchInput = ref<HTMLInputElement | null>(null)
const keywords = computed(() => query.value.trim().toLowerCase().split(/\s+/).filter(Boolean))
const filteredItems = computed(() => {
  if (!keywords.value.length) return items.value
  return items.value.filter(item => {
    const metadata = item.metadata || {}
    const fields = [
      targetTitle(item), [metadata.sourceIP, metadata.sourcePort].filter(Boolean).join(':'), metadata.network,
      metadata.process, item.rule, item.rulePayload, ...(item.chains || []),
    ].join(' ').toLowerCase()
    return keywords.value.every(word => fields.includes(word))
  })
})

function clearSearch() {
  query.value = ''
  searchInput.value?.focus()
}
function target(item: ConnectionItem) {
  const metadata = item.metadata || {}
  const host = String(metadata.host || '').trim()
  const ip = String(metadata.destinationIP || '').trim()
  const port = String(metadata.destinationPort || '').trim()
  const value = host || ip || '-'
  return port && value !== '-' ? `${value}:${port}` : value
}
function targetTitle(item: ConnectionItem) {
  const value = target(item), host = String(item.metadata?.host || '').trim(), ip = String(item.metadata?.destinationIP || '').trim(), port = String(item.metadata?.destinationPort || '').trim()
  return host && ip && ip !== host ? `${value} · ${ip}${port ? `:${port}` : ''}` : value
}
function rulePayloadLabel(item: ConnectionItem) {
  const payload = String(item.rulePayload || '').trim()
  return String(item.rule || '').toLowerCase() === 'geoip' && /^[a-z]{2}$/i.test(payload) ? payload.toUpperCase() : payload
}
let latestLoad = 0
async function load() {
  const request = ++latestLoad
  loading.value = true
  try {
    const response = await api<ConnectionsResponse>('/api/connections')
    if (request === latestLoad) {
      data.value = response
      error.value = ''
    }
  } catch (cause) {
    if (request === latestLoad) error.value = errorMessage(cause)
  } finally {
    if (request === latestLoad) loading.value = false
  }
}
async function close(id?: string) {
  if (!id && !confirm(t(keywords.value.length ? '关闭所有当前连接，包括筛选结果以外的连接？' : '关闭所有当前连接？'))) return
  try {
    await api(id ? `/api/connections/${encodeURIComponent(id)}` : '/api/connections', { method: 'DELETE' })
    notify(id ? '连接已关闭' : '已关闭全部连接')
    await load()
  } catch (cause) { notify(errorMessage(cause), true) }
}
defineExpose({ refreshPage: load })
onMounted(load)
</script>

<template>
  <Teleport defer to="#page-title-meta">
    <div class="connection-summary">
      <span class="rule-count" aria-live="polite">{{ loading ? t('加载中…') : error ? '—' : keywords.length ? t('匹配 {arg0} / {arg1} 个活动连接', { arg0: filteredItems.length, arg1: items.length }) : countLabel(items.length, '个活动连接') }}</span>
      <span v-if="!loading && !error" class="connection-totals">{{ t('累计上传') }} {{ t(formatBytes(data.uploadTotal)) }} {{ t('· 下载') }} {{ t(formatBytes(data.downloadTotal)) }}</span>
    </div>
  </Teleport>

  <Teleport defer to="#page-actions">
    <div class="rule-search connection-search">
      <Search :size="14" :stroke-width="1.8" aria-hidden="true" />
      <input ref="searchInput" v-model="query" :aria-label="t('筛选连接')" :placeholder="t('搜索地址、进程、规则或代理链')" autocomplete="off" @keydown.esc="clearSearch">
      <button v-if="query" type="button" class="search-clear" :aria-label="t('清空搜索')" @click="clearSearch">×</button>
    </div>
    <button class="danger small" :disabled="loading || !!error || !items.length" @click="close()">{{ t('关闭全部') }}</button>
  </Teleport>

  <AsyncState :loading="loading" :error="t(error)">
    <div v-if="filteredItems.length" class="card table-wrap connections-table-wrap persistent-horizontal-scrollbar">
      <table class="connections-table">
        <thead>
          <tr>
            <th>{{ t('目标') }}</th>
            <th>{{ t('进程') }}</th>
            <th>{{ t('规则') }}</th>
            <th>{{ t('代理链') }}</th>
            <th class="conn-bytes-cell">{{ t('上传') }}</th>
            <th class="conn-bytes-cell">{{ t('下载') }}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in filteredItems" :key="item.id">
            <td class="conn-target-cell"><div class="conn-target" :title="targetTitle(item)">{{ target(item) }}</div></td>
            <td class="conn-process-cell"><div class="conn-process" :title="item.metadata?.process || '-'">{{ item.metadata?.process || '-' }}</div></td>
            <td class="conn-rule-cell">
              <div class="conn-rule-inline">
                <span class="tag">{{ t(item.rule || '-') }}</span>
                <span v-if="rulePayloadLabel(item)" class="muted conn-rule-payload" :title="item.rulePayload || ''">· {{ rulePayloadLabel(item) }}</span>
              </div>
            </td>
            <td class="conn-chain-cell" :title="(item.chains || []).join(' → ')">{{ (item.chains || []).join(' → ') }}</td>
            <td class="conn-bytes-cell">{{ t(formatBytes(item.upload)) }}</td>
            <td class="conn-bytes-cell">{{ t(formatBytes(item.download)) }}</td>
            <td class="conn-close-cell"><button class="iconbtn" :aria-label="t(`关闭 ${target(item)} 连接`)" @click="close(item.id)">×</button></td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-else class="empty">{{ t(items.length ? '没有匹配的连接' : '当前没有活动连接') }}</div>
  </AsyncState>
</template>

<style scoped>
.connection-summary { display: flex; align-items: center; flex-wrap: wrap; gap: 2px 8px; }
.connection-totals { color: var(--muted); font-size: var(--text-sm); }
</style>
