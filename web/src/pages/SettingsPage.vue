<script setup lang="ts">
import { logDisplayLimit, logLineOptions, loadLogDisplayLimit, logDisplayLoading, logDisplaySaving, logDisplayReady, logDisplayError, saveLogDisplayLimit } from '@/services/log-view'
import TunRuntimeStatus from '@/components/settings/TunRuntimeStatus.vue'
import { useTunState } from '@/composables/useTunState'
import AppSelect from '@/components/AppSelect.vue'
import SettingsSearch from '@/components/settings/SettingsSearch.vue'
import type { SettingsSearchEntry } from '@/services/settings-search'
import { t } from '@/services/i18n'
import { createSettingsLoader, settingsResources } from '@/services/settings-loading'

import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import ChangelogModal from '@/components/ChangelogModal.vue'
import PortConflictHelp from '@/components/PortConflictHelp.vue'
import AsyncState from '@/components/AsyncState.vue'
import TunStackFields from '@/components/settings/TunStackFields.vue'
import HelpPopover from '@/components/HelpPopover.vue'
import ControllerListenAddress from '@/components/settings/ControllerListenAddress.vue'
import PortRow from '@/components/settings/PortRow.vue'
import SettingToggle from '@/components/settings/SettingToggle.vue'
import ProxyBindAddress from '@/components/settings/ProxyBindAddress.vue'
import IndependentListeners from '@/components/settings/IndependentListeners.vue'
import TunDiagnosticsPanel from '@/components/settings/TunDiagnostics.vue'
import ProxyAuthenticationSettings from '@/components/settings/ProxyAuthentication.vue'
import { useBypassPagePreference } from '@/composables/useBypassPagePreference'
import { refreshCoreHealth } from '@/composables/useCoreHealth'
import { useAutosave } from '@/composables/useAutosave'
import { useAppUpdateNotice } from '@/composables/useAppUpdateNotice'
import { useAppInstall } from '@/composables/useAppInstall'
import { api, APP_PREFIX, errorMessage, jsonRequest } from '@/services/api'
import { coreUpdateFailure, type CoreUpdateProgress } from '@/services/core-update'
import { formatBytes, formatTime } from '@/services/format'
import { openStatusStream } from '@/services/status-stream'
import { notify } from '@/services/toast'
import type { AppIconsResponse, AppUpdateInfo, CoreMode, DnsMapping, DnsSetting, GeoAsset, GeoStatus, HostMapping, ManagerSettings, NetworkSetting, NetworkSettingsResponse, PortSetting, ProxyAuthentication, ProxyEnvironmentResponse, SystemStatus, TunFeatures, TunSetting } from '@/types/api'

import { runtime } from '@/services/runtime'

type Section = 'core' | 'network' | 'dns' | 'tun' | 'advanced' | 'behavior' | 'bypass' | 'update'
type NetworkForm = {
  controller: PortSetting; mixed: PortSetting; socks: PortSetting; http: PortSetting; redir: PortSetting; tproxy: PortSetting
  allowLan: boolean; bindAddress: string; core: { ipv6: boolean; unifiedDelay: boolean }; tun: Required<TunSetting>; dnsOverrideEnabled: boolean; dnsEnabled: boolean; dns: Required<DnsSetting>
}
type ProxyEnvForm = { enabled: boolean; followMixedPort: boolean; port: number; noProxy: string; targets: { environment: boolean; profile: boolean; bashrc: boolean } }
type TunOperationStatus = { active?: boolean; enabled?: boolean; stage?: string; message?: string }

const defaultDns: Required<DnsSetting> = {
  enable: true, listen: '127.0.0.1:1053', enhancedMode: 'fake-ip', fakeIpRange: '198.18.0.1/16', fakeIpRange6: 'fdfe:dcba:9876::1/64', fakeIpFilterMode: 'blacklist', ipv6: true, preferH3: false, respectRules: false, useHosts: false, useSystemHosts: false, directNameserverFollowPolicy: false,
  defaultNameserver: ['system', '223.6.6.6', '8.8.8.8', '2400:3200::1', '2001:4860:4860::8888'], nameserver: ['8.8.8.8', 'https://doh.pub/dns-query', 'https://dns.alidns.com/dns-query'], fallback: [], proxyServerNameserver: ['https://doh.pub/dns-query', 'https://dns.alidns.com/dns-query', 'tls://223.5.5.5'], directNameserver: [], fakeIpFilter: ['*.lan', '*.local', '*.arpa', 'time.*.com', 'ntp.*.com', '+.market.xiaomi.com', 'localhost.ptlogin2.qq.com', '*.msftncsi.com', 'www.msftconnecttest.com'], nameserverPolicy: [], fallbackGeoip: true, fallbackGeoipCode: 'CN', fallbackIpCidr: ['240.0.0.0/4', '0.0.0.0/32'], fallbackDomain: ['+.google.com', '+.facebook.com', '+.youtube.com'], hosts: [],
}
const defaultNetwork = (): NetworkForm => ({
  controller: { enabled: true, port: 9090 }, mixed: { enabled: true, port: 7890 }, socks: { enabled: false, port: 7898 }, http: { enabled: false, port: 7899 }, redir: { enabled: false, port: 7895 }, tproxy: { enabled: false, port: 7896 }, allowLan: false, bindAddress: '*',
  core: { ipv6: true, unifiedDelay: false }, tun: { enabled: false, stack: '', congestionController: '', mtu: 1500, routeExcludeAddress: [], autoRoute: true, autoRedirect: true, autoDetectInterface: true, dnsHijack: false, strictRoute: false }, dnsOverrideEnabled: false, dnsEnabled: false, dns: structuredClone(defaultDns),
})

const requestedSectionValue = new URLSearchParams(location.hash.split('?')[1] || '').get('section')
const requestedSection = (['core', 'network', 'dns', 'tun', 'advanced', 'behavior', 'bypass', 'update'] as Section[]).find(section => section === requestedSectionValue) || null
const open = ref<Section>(requestedSection || 'core'), busy = ref(''), tunSwitching = ref(false)
const tunProgress = ref('')
const tunFeatures = ref<TunFeatures>({})
const changelogOpen = ref(false), changelogLatest = ref(false)
function showChangelog(latest = false) { changelogLatest.value = latest; changelogOpen.value = true }
const coreTabs = [{ key: 'manage', label: '内核管理' }, { key: 'connection', label: '连接管理' }, { key: 'delay', label: '延迟测试' }, { key: 'geo', label: 'GEO 数据' }] as const
const coreTab = ref<(typeof coreTabs)[number]['key']>('manage')
const dnsTabs = [{ key: 'basic', label: '基础设置' }, { key: 'servers', label: '解析服务器' }, { key: 'fake-ip', label: 'Fake IP 与域名策略' }, { key: 'fallback', label: '回退过滤' }, { key: 'hosts', label: 'Hosts 映射' }] as const
const dnsTab = ref<(typeof dnsTabs)[number]['key']>('basic')
function navigateCoreTab(event: KeyboardEvent, index: number) {
  let next = index
  if (event.key === 'ArrowRight') next = (index + 1) % coreTabs.length
  else if (event.key === 'ArrowLeft') next = (index + coreTabs.length - 1) % coreTabs.length
  else if (event.key === 'Home') next = 0
  else if (event.key === 'End') next = coreTabs.length - 1
  else return
  event.preventDefault()
  coreTab.value = coreTabs[next]!.key
  document.getElementById(`core-tab-${coreTab.value}`)?.focus()
}
function navigateDnsTab(event: KeyboardEvent, index: number) {
  let next = index
  if (event.key === 'ArrowRight') next = (index + 1) % dnsTabs.length
  else if (event.key === 'ArrowLeft') next = (index + dnsTabs.length - 1) % dnsTabs.length
  else if (event.key === 'Home') next = 0
  else if (event.key === 'End') next = dnsTabs.length - 1
  else return
  event.preventDefault()
  dnsTab.value = dnsTabs[next]!.key
  document.getElementById(`dns-tab-${dnsTab.value}`)?.focus()
}
const selectedCoreMode = ref<Exclude<CoreMode, 'auto'>>('managed')
const coreModeError = ref('')
const networkOffline = ref(false)
const controllerHost = ref<string>()
const externalSecret = ref('')
const clearExternalSecret = ref(false)
const revealedSecret = ref('')
const secretVisible = ref(false)
const secretLoading = ref(false)
const { enabled: bypassPageEnabled, sync: syncBypassPreference } = useBypassPagePreference()
const bypassPreferenceSaving = ref(false)
async function saveBypassPreference() {
  if (bypassPreferenceSaving.value) return
  bypassPreferenceSaving.value = true
  try {
    const saved = await api<ManagerSettings>('/api/settings', jsonRequest('PUT', { bypassPageEnabled: manager.bypassPageEnabled === true }))
    syncBypassPreference(saved); manager.bypassPageEnabled = bypassPageEnabled.value
    notify(bypassPageEnabled.value ? '已显示旁路由菜单' : '已隐藏旁路由菜单')
  } catch (cause) { manager.bypassPageEnabled = bypassPageEnabled.value; notify(errorMessage(cause), true) }
  finally { bypassPreferenceSaving.value = false }
}
const system = ref<SystemStatus>({}), manager = reactive<ManagerSettings>({ bypassPageEnabled: false, notifyAppUpdates: true, healthcheckUrl: 'http://cp.cloudflare.com/generate_204', healthcheckTimeout: 5000 }), network = reactive<NetworkForm>(defaultNetwork())
const tunRouteExcludeText = ref('')
const proxyAuthentication = ref<ProxyAuthentication>({ accounts: [], skipAuthPrefixes: [] })
const authSaving = ref(false)
const independentMaster = ref(false), independentMasterReady = ref(false), independentScope = ref('')
async function saveIndependentMaster(value: boolean) {
  const result = await api<NetworkSettingsResponse>('/api/network/settings', jsonRequest('PUT', { independentListenersEnabled: value, listenerScope: independentScope.value }))
  independentMaster.value = result.settings?.independentListenersEnabled ?? value
}
async function loadProxyAuthentication() {
  const result = await api<NetworkSettingsResponse>('/api/network/settings')
  if (!result.settings?.proxyAuthentication) throw new Error('读取代理认证配置失败')
  proxyAuthentication.value = result.settings.proxyAuthentication
  return proxyAuthentication.value
}
async function saveProxyAuthentication(value: ProxyAuthentication) {
  authSaving.value = true
  try {
    const result = await api<NetworkSettingsResponse>('/api/network/settings', jsonRequest('PUT', { proxyAuthentication: value }))
    proxyAuthentication.value = result.settings?.proxyAuthentication || value
    notify(result.activation === 'saved-only' ? '代理认证配置已保存，启动 Core 后生效' : '代理认证设置已保存并生效')
  } finally { authSaving.value = false }
}
const environment = ref<ProxyEnvironmentResponse>({}), proxyForm = reactive<ProxyEnvForm>({ enabled: true, followMixedPort: true, port: 7890, noProxy: 'localhost,127.0.0.1,::1', targets: { environment: true, profile: true, bashrc: true } })
const proxyBypassInput = ref('')
const { tunState: liveTunState, refreshTunState } = useTunState()
const coordinatedTunBusy = computed(() => liveTunState.value.phase === 'switching')
watch(liveTunState, state => {
  if (state.phase === 'stopped') networkOffline.value = true
  else if (state.phase === 'enabled' || state.phase === 'disabled') networkOffline.value = false
  if (state.capability) { tunSupported.value = state.capability.supported === true; tunSupportText.value = state.capability.message || '' }
  if (!tunSwitching.value && netSave.state.value !== 'pending' && netSave.state.value !== 'saving' && state.phase !== 'switching') {
    const enabled = state.runtimeEnabled ?? state.desiredEnabled
    if (typeof enabled === 'boolean') network.tun.enabled = enabled
  }
})
const icons = ref<AppIconsResponse>({}), selectedIcon = ref('cat-orbit'), tunSupported = ref(true), tunSupportText = ref('当前 Mihomo 具备 TUN 所需权限，可直接启用')
const geo = ref<GeoStatus>({}), geoForm = reactive({ autoUpdate: false, updateInterval: 24 }), geoBusy = ref(''), geoState = ref<'idle' | 'saving' | 'updating' | 'success' | 'error'>('idle'), geoMessage = ref('')
const dnsText = reactive({ defaultNameserver: '', nameserver: '', fallback: '', proxyServerNameserver: '', directNameserver: '', fakeIpFilter: '', nameserverPolicy: '', fallbackIpCidr: '', fallbackDomain: '', hosts: '' })
const netSave = useAutosave<NetworkSettingsResponse>('/api/network/settings', { progressEndpoint: '/api/network/settings/status', mergePending: true, onSaved: result => {
  if (typeof result.settings?.dnsEnabled === 'boolean') network.dnsEnabled = result.settings.dnsEnabled
  if (result.settings?.bindAddress) network.bindAddress = result.settings.bindAddress
  if (result.settings?.controller?.host) controllerHost.value = result.settings.controller.host
  if (result.controller) manager.controller = result.controller
  if (result.proxyEnvironment) {
    environment.value = result.proxyEnvironment
    const syncedPort = Number(result.proxyEnvironment.management?.settings?.port || 0)
    if (proxyForm.followMixedPort && syncedPort > 0) proxyForm.port = syncedPort
  }
} }), dnsSave = useAutosave<NetworkSettingsResponse>('/api/network/settings', { onSaved: result => { if (typeof result.settings?.dnsEnabled === 'boolean') network.dnsEnabled = result.settings.dnsEnabled } }), behaviorSave = useAutosave('/api/settings')
const { available: appUpdateAvailable, info: appUpdate, applyResult: applyAppUpdateResult, check: checkAppUpdateNotice, setEnabled: setAppUpdateNoticeEnabled } = useAppUpdateNotice()
const { status: appInstall, supported: appInstallSupported, reason: appInstallReason, disconnected: appInstallDisconnected, active: appInstallActive, progressVisible: appInstallProgressVisible, refresh: refreshAppInstall, start: startAppInstall, clearing: clearingAppInstall, clearFailure } = useAppInstall()
const appInstallMessage = computed(() => appInstallDisconnected.value ? '正在等待应用重新连接…' : ({ idle: '', queued: '正在准备更新…', downloading: '正在下载更新…', verifying: '正在校验更新包…', installing: '正在安装更新，应用会短暂断开…', restarting: '正在启动新版应用…', success: '更新完成', error: '更新失败' })[appInstall.value.stage])
const envSave = useAutosave<ProxyEnvironmentResponse>('/api/system/proxy-environment', { onSaved: result => { environment.value = result } })
const netState = netSave.state, netMessage = netSave.message, dnsState = dnsSave.state, dnsMessage = dnsSave.message, behaviorState = behaviorSave.state, behaviorMessage = behaviorSave.message, envState = envSave.state, envMessage = envSave.message
let closeTunProgressStream: (() => void) | null = null
let geoMessageTimer: ReturnType<typeof setTimeout> | null = null
const dnsServerFields: Array<{ key: keyof Pick<typeof dnsText, 'defaultNameserver' | 'nameserver' | 'fallback' | 'proxyServerNameserver' | 'directNameserver'>; label: string }> = [{ key: 'defaultNameserver', label: '默认域名服务器' }, { key: 'nameserver', label: '域名服务器' }, { key: 'fallback', label: '回退服务器' }, { key: 'proxyServerNameserver', label: '代理节点 DNS' }, { key: 'directNameserver', label: '直连域名服务器' }]

const allCategories: Array<{ key: Section; title: string; description: string }> = [
  { key: 'core', title: 'Mihomo Core 设置', description: '运行方式、启动行为、内核启停与更新、Controller 及 GEO 数据' },
  { key: 'network', title: '网络与端口', description: '代理端口、IPv6、统一延迟与局域网选项' },
  { key: 'dns', title: 'DNS 与解析', description: 'Mihomo DNS、解析服务器、Fake IP、回退策略与 Hosts' },
  { key: 'tun', title: '虚拟网卡(TUN)设置', description: 'TUN 详细参数与系统流量接管' },
  { key: 'advanced', title: '环境变量设置', description: '管理系统登录与 Shell 的代理环境变量' },
  { key: 'behavior', title: '其他设置', description: '软件图标、应用外观与日志显示' },
  { key: 'bypass', title: '旁路由', description: '控制旁路由菜单与页面检查' },
  { key: 'update', title: '更新设置', description: '应用版本、检查更新与更新提示' },
]
const categories = computed(() => allCategories.filter(item => (item.key !== 'advanced' || runtime.value.capabilities.hostProxyEnvironment)).map(item => {
  if (item.key === 'update' && runtime.value.platform === 'linux') return { ...item, description: 'Linux 安装包版本与升级方式' }
  if (item.key === 'update' && runtime.value.platform === 'docker') return { ...item, description: 'Docker 镜像版本与升级方式' }
  return item
}))
const dnsStatus = computed(() => dnsState.value === 'idle' ? (network.dnsOverrideEnabled ? '已启用 DNS 覆写' : 'DNS 覆写已关闭') : dnsMessage.value)
const proxyAvailable = computed(() => system.value.available !== false && system.value.privileged !== false && Boolean(environment.value.management))
const latestAppVersion = computed(() => String(appUpdate.value.latest?.tag || '--').replace(/^v/, ''))
const proxyBypassItems = computed(() => [...new Set(proxyForm.noProxy.split(',').map(item => item.trim()).filter(Boolean))])


const settingSearchCatalog: Array<SettingsSearchEntry & { section: Section; tab: string }> = [
  { section: 'network', tab: '', label: '独立代理入口', selector: '.independent-setting', keywords: 'listeners socks5 http mixed 节点 端口' },
  {"section": "network", "tab": "", "label": "混合代理端口", "selector": "#netMixed", "keywords": "mixed-port"},
  {"section": "network", "tab": "", "label": "Controller API", "selector": "#netController", "keywords": "external-controller"},
  {"section": "network", "tab": "", "label": "SOCKS5 代理端口", "selector": "#netSocks", "keywords": "socks-port"},
  {"section": "network", "tab": "", "label": "HTTP(S) 代理端口", "selector": "#netHttp", "keywords": "port"},
  {"section": "network", "tab": "", "label": "Redir 透明代理端口", "selector": "#netRedir", "keywords": "redir-port"},
  {"section": "network", "tab": "", "label": "TProxy 透明代理端口", "selector": "#netTproxy", "keywords": "tproxy-port"},
  {"section": "network", "tab": "", "label": "全局 IPv6", "selector": "[data-setting=\"setting-network-core-ipv6\"]", "keywords": "ipv6"},
  {"section": "network", "tab": "", "label": "统一延迟", "selector": "[data-setting=\"setting-network-core-unifiedDelay\"]", "keywords": "unified-delay RTT"},
  {"section": "network", "tab": "", "label": "代理认证", "selector": ".auth-setting", "keywords": "authentication username password"},
  {"section": "network", "tab": "", "label": "监听地址", "selector": ".lan-setting", "keywords": "bind-address allow-lan 局域网"},
  {"section": "core", "tab": "manage", "label": "Mihomo Core", "selector": ".core-update-row", "keywords": "内核 更新 停止 重启 core"},
  {"section": "core", "tab": "manage", "label": "Core 运行方式", "selector": ".core-mode-section", "keywords": "managed external 托管 外部"},
  {"section": "core", "tab": "manage", "label": "重启 Core 后恢复策略组选择", "selector": "#persist-selections", "keywords": "persistSelections"},
  {"section": "core", "tab": "connection", "label": "连接设置", "selector": ".core-connection-section", "keywords": "Controller Secret 自动检测"},
  {"section": "core", "tab": "delay", "label": "测试地址", "selector": "#core-healthcheck-preset", "keywords": "healthcheck URL 延迟 测速"},
  {"section": "core", "tab": "delay", "label": "超时", "selector": "#core-healthcheck-timeout", "keywords": "timeout 延迟 测速"},
  {"section": "core", "tab": "geo", "label": "GEO 数据", "selector": "#core-panel-geo", "keywords": "GeoIP GeoSite MMDB ASN 自动更新 周期"},
  {"section": "dns", "tab": "basic", "label": "DNS 覆写", "selector": ".dns-overview", "keywords": "override"},
  {"section": "dns", "tab": "basic", "label": "DNS 监听地址", "selector": "#dns-listen", "keywords": "listen"},
  {"section": "dns", "tab": "basic", "label": "Fake IP IPv4 范围", "selector": "#dns-fake-ip-range", "keywords": "fake-ip-range"},
  {"section": "dns", "tab": "basic", "label": "Fake IP IPv6 范围", "selector": "#dns-fake-ip-range6", "keywords": "fake-ip-range6"},
  {"section": "dns", "tab": "basic", "label": "增强模式", "selector": "[data-setting=\"dns-enhancedMode\"]", "keywords": "enhancedMode"},
  {"section": "dns", "tab": "basic", "label": "Fake IP 过滤模式", "selector": "[data-setting=\"dns-fakeIpFilterMode\"]", "keywords": "fakeIpFilterMode"},
  {"section": "dns", "tab": "basic", "label": "启用 DNS", "selector": "[data-setting=\"setting-network-dns-enable\"]", "keywords": "enable"},
  {"section": "dns", "tab": "basic", "label": "IPv6 DNS 解析", "selector": "[data-setting=\"setting-network-dns-ipv6\"]", "keywords": "ipv6"},
  {"section": "dns", "tab": "basic", "label": "优先使用 HTTP/3", "selector": "[data-setting=\"setting-network-dns-preferH3\"]", "keywords": "preferH3"},
  {"section": "dns", "tab": "basic", "label": "DNS 遵循路由规则", "selector": "[data-setting=\"setting-network-dns-respectRules\"]", "keywords": "respectRules"},
  {"section": "dns", "tab": "basic", "label": "使用配置 Hosts", "selector": "[data-setting=\"setting-network-dns-useHosts\"]", "keywords": "useHosts"},
  {"section": "dns", "tab": "basic", "label": "使用系统 Hosts", "selector": "[data-setting=\"setting-network-dns-useSystemHosts\"]", "keywords": "useSystemHosts"},
  {"section": "dns", "tab": "basic", "label": "直连 DNS 遵循策略", "selector": "[data-setting=\"setting-network-dns-directNameserverFollowPolicy\"]", "keywords": "directNameserverFollowPolicy"},
  {"section": "dns", "tab": "servers", "label": "默认域名服务器", "selector": "#dns-server-defaultNameserver", "keywords": "defaultNameserver"},
  {"section": "dns", "tab": "servers", "label": "域名服务器", "selector": "#dns-server-nameserver", "keywords": "nameserver"},
  {"section": "dns", "tab": "servers", "label": "回退服务器", "selector": "#dns-server-fallback", "keywords": "fallback"},
  {"section": "dns", "tab": "servers", "label": "代理节点 DNS", "selector": "#dns-server-proxyServerNameserver", "keywords": "proxyServerNameserver"},
  {"section": "dns", "tab": "servers", "label": "直连域名服务器", "selector": "#dns-server-directNameserver", "keywords": "directNameserver"},
  {"section": "dns", "tab": "fake-ip", "label": "Fake IP 过滤", "selector": "#dns-fake-ip-filter", "keywords": "fake-ip-filter"},
  {"section": "dns", "tab": "fake-ip", "label": "域名服务器策略", "selector": "#dns-nameserver-policy", "keywords": "nameserver-policy"},
  {"section": "dns", "tab": "fallback", "label": "GeoIP 国家代码", "selector": "#dns-fallback-geoip-code", "keywords": "geoip-code"},
  {"section": "dns", "tab": "fallback", "label": "污染结果 IP CIDR", "selector": "#dns-fallback-ip-cidr", "keywords": "ipcidr"},
  {"section": "dns", "tab": "fallback", "label": "直接使用 fallback 的域名", "selector": "#dns-fallback-domain", "keywords": "domain"},
  {"section": "dns", "tab": "hosts", "label": "Hosts 映射", "selector": "#dns-hosts", "keywords": "hosts"},
  {"section": "dns", "tab": "fallback", "label": "启用 GeoIP 过滤", "selector": "[data-setting=\"setting-network-dns-fallbackGeoip\"]", "keywords": "geoip"},
  {"section": "tun", "tab": "", "label": "TUN 详细设置", "selector": ".tun-section-heading", "keywords": "启用 虚拟网卡"},
  {"section": "tun", "tab": "", "label": "TUN 协议栈", "selector": ".tun-main-grid", "keywords": "stack mips mixed system gvisor 拥塞控制 bbr"},
  {"section": "tun", "tab": "", "label": "MTU", "selector": "#settings-tun-mtu", "keywords": "mtu"},
  {"section": "tun", "tab": "", "label": "排除自定义网段", "selector": "#settings-tun-route-exclude", "keywords": "route-exclude-address CIDR"},
  {"section": "tun", "tab": "", "label": "自动路由", "selector": "[data-setting=\"setting-network-tun-autoRoute\"]", "keywords": "autoRoute"},
  {"section": "tun", "tab": "", "label": "Auto Redirect", "selector": "[data-setting=\"setting-network-tun-autoRedirect\"]", "keywords": "autoRedirect"},
  {"section": "tun", "tab": "", "label": "自动检测出口网卡", "selector": "[data-setting=\"setting-network-tun-autoDetectInterface\"]", "keywords": "autoDetectInterface"},
  {"section": "tun", "tab": "", "label": "DNS 劫持", "selector": "[data-setting=\"setting-network-tun-dnsHijack\"]", "keywords": "dnsHijack"},
  {"section": "tun", "tab": "", "label": "严格路由", "selector": "[data-setting=\"setting-network-tun-strictRoute\"]", "keywords": "strictRoute"},
  {"section": "advanced", "tab": "", "label": "启用代理环境变量", "selector": "[data-setting=\"setting-proxyForm-enabled\"]", "keywords": "HTTP_PROXY HTTPS_PROXY"},
  {"section": "advanced", "tab": "", "label": "自动跟随 Mixed Port", "selector": "[data-setting=\"setting-proxyForm-followMixedPort\"]", "keywords": "mixed-port"},
  {"section": "advanced", "tab": "", "label": "系统登录环境", "selector": "[data-setting=\"setting-proxyForm-targets-environment\"]", "keywords": "environment"},
  {"section": "advanced", "tab": "", "label": "登录 Shell", "selector": "[data-setting=\"setting-proxyForm-targets-profile\"]", "keywords": "profile"},
  {"section": "advanced", "tab": "", "label": "Bash 交互环境", "selector": "[data-setting=\"setting-proxyForm-targets-bashrc\"]", "keywords": "bashrc"},
  {"section": "advanced", "tab": "", "label": "代理绕过设置", "selector": "#proxy-bypass-input", "keywords": "NO_PROXY"},
  {"section": "behavior", "tab": "", "label": "日志显示", "selector": ".log-display-settings", "keywords": "日志 行数 性能"},
  {"section": "behavior", "tab": "", "label": "软件图标", "selector": ".app-icon-settings", "keywords": "icon 外观"},
  {"section": "bypass", "tab": "", "label": "显示旁路由菜单", "selector": "#bypass-page-preference", "keywords": "旁路由 菜单 检查 显示 隐藏 bypassPageEnabled"},
  {"section": "update", "tab": "", "label": "更新设置", "selector": ".update-panel", "keywords": "版本 应用 更新 通知"},
]
const settingSearchEntries = computed<SettingsSearchEntry[]>(() => [...settingSearchCatalog.filter(item => categories.value.some(category => category.key === item.section)).map(item => ({
  ...item, path: [t(categoryLabels[item.section]), t((item.section === 'core' ? coreTabs : item.section === 'dns' ? dnsTabs : []).find(tab => tab.key === item.tab)?.label || '')].filter(Boolean).join(' › '),
})), { section: 'language', tab: '', label: '界面语言', selector: '.language-select .app-select', keywords: 'language locale system English', path: t('设置') }])
let searchHighlightTimer: ReturnType<typeof setTimeout> | undefined
let highlightedSetting: HTMLElement | null = null
function clearSearchHighlight() {
  clearTimeout(searchHighlightTimer)
  highlightedSetting?.classList.remove('setting-search-highlight')
  highlightedSetting = null
}
async function revealSetting(entry: SettingsSearchEntry) {
  if (entry.section === 'language') {
    clearSearchHighlight()
    document.querySelector<HTMLElement>(entry.selector)?.focus()
    return
  }
  const item = settingSearchCatalog.find(item => item.selector === entry.selector && item.section === entry.section)
  if (!item) return
  clearSearchHighlight()
  selectSection(item.section)
  if (item.section === 'core') coreTab.value = item.tab as typeof coreTab.value
  if (item.section === 'dns') dnsTab.value = item.tab as typeof dnsTab.value
  await load(false)
  await nextTick()
  const target = document.querySelector<HTMLElement>(`#settings-panel-${item.section} ${item.selector}`)
  const wrapper = target?.closest<HTMLElement>('.field, .setting-toggle, .port-row') || target
  if (!wrapper) return
  wrapper.classList.add('setting-search-highlight')
  highlightedSetting = wrapper
  wrapper.scrollIntoView({ block: 'center', behavior: 'instant' })
  // Focus the wrapper: locating a result must not edit or activate a setting.
  if (!wrapper.hasAttribute('tabindex')) wrapper.setAttribute('tabindex', '-1')
  wrapper.focus({ preventScroll: true })
  searchHighlightTimer = setTimeout(clearSearchHighlight, 2400)
}
onBeforeUnmount(clearSearchHighlight)

function list(value: unknown) { return Array.isArray(value) ? value.map(String).join('\n') : '' }
function lines(value: string) { return value.split(/[\n,]+/).map(item => item.trim()).filter(Boolean) }
function mappings(value: string, kind: 'dns' | 'hosts'): DnsMapping[] | HostMapping[] {
  return value.split(/\r?\n/).map(line => line.trim()).filter(Boolean).map(line => {
    const at = line.indexOf('=')
    if (at <= 0) throw new Error(`${kind === 'hosts' ? 'Hosts' : '域名服务器策略'}每行必须使用“键 = 值”格式`)
    const key = line.slice(0, at).trim(), values = line.slice(at + 1).split(';').map(item => item.trim()).filter(Boolean)
    if (!key || !values.length) throw new Error(`${kind === 'hosts' ? 'Hosts' : '域名服务器策略'}存在空值`)
    return kind === 'hosts' ? { host: key, values } : { matcher: key, servers: values }
  }) as DnsMapping[] | HostMapping[]
}
function syncDnsText() {
  dnsText.defaultNameserver = list(network.dns.defaultNameserver); dnsText.nameserver = list(network.dns.nameserver); dnsText.fallback = list(network.dns.fallback); dnsText.proxyServerNameserver = list(network.dns.proxyServerNameserver); dnsText.directNameserver = list(network.dns.directNameserver); dnsText.fakeIpFilter = list(network.dns.fakeIpFilter); dnsText.nameserverPolicy = network.dns.nameserverPolicy.map(item => `${item.matcher} = ${item.servers.join('; ')}`).join('\n'); dnsText.fallbackIpCidr = list(network.dns.fallbackIpCidr); dnsText.fallbackDomain = list(network.dns.fallbackDomain); dnsText.hosts = network.dns.hosts.map(item => `${item.host} = ${item.values.join('; ')}`).join('\n')
}
const categoryLabels: Record<Section, string> = { core: '内核管理', network: '网络与端口', dns: 'DNS 与解析', tun: '虚拟网卡(TUN)设置', advanced: '环境变量设置', behavior: '其他设置', bypass: '旁路由', update: '更新设置' }
function selectSection(section: Section) {
  open.value = section
  document.querySelector<HTMLElement>('.content')?.scrollTo({ top: 0 })
  history.replaceState(history.state, '', `#settings?section=${section}`)
}
function navigateCategory(event: KeyboardEvent, index: number) {
  let next = index
  if (event.key === 'ArrowRight') next = (index + 1) % categories.value.length
  else if (event.key === 'ArrowLeft') next = (index + categories.value.length - 1) % categories.value.length
  else if (event.key === 'Home') next = 0
  else if (event.key === 'End') next = categories.value.length - 1
  else return
  event.preventDefault()
  const category = categories.value[next]!
  selectSection(category.key)
  document.getElementById(`settings-tab-${category.key}`)?.focus()
}
async function openSettingsSection(section: Section) {
  selectSection(section)
  await nextTick()
  document.getElementById(`settings-tab-${section}`)?.focus()
}
function numericDelay(value: number | Event | undefined, fallback: number) { return typeof value === 'number' ? value : fallback }
function platformLabel(value?: string) {
  const platform = String(value || '').trim().toLowerCase()
  if (platform === 'x86' || platform === 'amd64' || platform === 'x86_64') return 'x86_64'
  if (platform === 'arm' || platform === 'aarch64' || platform === 'arm64') return 'arm64'
  return value || '--'
}
function saveNetwork(key: 'controller' | 'mixed' | 'socks' | 'http' | 'redir' | 'tproxy' | 'allowLan' | 'bindAddress' | 'ipv6' | 'unifiedDelay', delay = 250) {
  const payload: Record<string, unknown> = {}
  if (key === 'ipv6' || key === 'unifiedDelay') payload.core = { [key]: network.core[key] }
  else if (key === 'allowLan') payload.allowLan = network.allowLan
  else if (key === 'bindAddress') payload.bindAddress = network.bindAddress
  else {
    payload[key] = { ...network[key], enabled: key === 'controller' || network[key].enabled }
    if (key === 'mixed' && network.mixed.enabled) {
      for (const other of ['socks', 'http', 'redir', 'tproxy'] as const) {
        if (network[other].enabled) { network[other].enabled = false; payload[other] = { ...network[other] } }
      }
    }
  }
  netSave.queue(payload, delay)
}
async function saveListenAddress(patch: { bindAddress: string } | { controller: { host: string } }) {
  netSave.queue(patch, 0)
  await netSave.flush()
  if (netState.value === 'error') throw new Error(netMessage.value)
}

function saveTunSettings(key: keyof Required<TunSetting>, delay = 250) {
  if (key === 'routeExcludeAddress') network.tun.routeExcludeAddress = lines(tunRouteExcludeText.value)
  const tun: Partial<TunSetting> = { [key]: network.tun[key] }
  if (key === 'autoRoute' && !network.tun.autoRoute) { network.tun.autoRedirect = false; tun.autoRedirect = false }
  netSave.queue({ tun }, delay)
}
async function toggleTunSetting() {
  const next = network.tun.enabled
  const previous = !next
  tunSwitching.value = true
  tunProgress.value = next ? '正在准备开启 TUN…' : '正在准备关闭 TUN…'
  closeTunProgressStream?.()
  closeTunProgressStream = openStatusStream<TunOperationStatus>('/api/network/tun/status', status => {
    if (tunSwitching.value && status.active && status.message) tunProgress.value = status.message
  })
  try {
    const result = await api<{ enabled?: boolean }>('/api/network/tun', jsonRequest('PUT', { enabled: next }))
    if (result.enabled !== next) throw new Error('TUN 状态未按预期生效')
    notify(next ? '虚拟网卡(TUN)模式已开启' : '虚拟网卡(TUN)模式已关闭')
  } catch (cause) {
    network.tun.enabled = previous
    notify(errorMessage(cause), true)
  } finally {
    tunSwitching.value = false
    closeTunProgressStream?.()
    closeTunProgressStream = null
    tunProgress.value = ''
    void refreshTunState()
  }
}
function dnsPayload() {
  network.dns.defaultNameserver = lines(dnsText.defaultNameserver); network.dns.nameserver = lines(dnsText.nameserver); network.dns.fallback = lines(dnsText.fallback); network.dns.proxyServerNameserver = lines(dnsText.proxyServerNameserver); network.dns.directNameserver = lines(dnsText.directNameserver); network.dns.fakeIpFilter = lines(dnsText.fakeIpFilter); network.dns.nameserverPolicy = mappings(dnsText.nameserverPolicy, 'dns') as DnsMapping[]; network.dns.fallbackIpCidr = lines(dnsText.fallbackIpCidr); network.dns.fallbackDomain = lines(dnsText.fallbackDomain); network.dns.hosts = mappings(dnsText.hosts, 'hosts') as HostMapping[]; network.dns.fallbackGeoipCode = network.dns.fallbackGeoipCode.trim().toUpperCase()
  return { dnsOverrideEnabled: network.dnsOverrideEnabled, dns: network.dns }
}
function saveDns(delay = 1000) { try { dnsSave.queue(dnsPayload(), delay) } catch (cause) { notify(errorMessage(cause), true) } }
function resetDns() { Object.assign(network.dns, structuredClone(defaultDns)); syncDnsText(); saveDns(0); notify('已恢复默认值，并自动保存') }
const healthcheckPresets = [
  { id: 'cloudflare', label: 'Cloudflare（HTTP）', url: 'http://cp.cloudflare.com/generate_204' },
  { id: 'gstatic', label: 'Google gstatic（HTTPS）', url: 'https://www.gstatic.com/generate_204' },
] as const
const healthcheckTimeoutSeconds = computed({
  get: () => Number(manager.healthcheckTimeout || 5000) / 1000,
  set: (value: number) => { manager.healthcheckTimeout = value * 1000 },
})
const customHealthcheckMode = ref(false)
const customHealthcheckUrl = ref('')
const healthcheckPreset = computed(() => customHealthcheckMode.value ? 'custom' : healthcheckPresets.find(item => item.url === manager.healthcheckUrl)?.id || 'custom')
function changeHealthcheckPreset(value: string) {
  if (healthcheckPreset.value === 'custom') customHealthcheckUrl.value = manager.healthcheckUrl || ''
  customHealthcheckMode.value = value === 'custom'
  if (value === 'custom') {
    manager.healthcheckUrl = customHealthcheckUrl.value || manager.healthcheckUrl
    saveBehavior()
    return
  }
  const preset = healthcheckPresets.find(item => item.id === value)
  if (preset) { manager.healthcheckUrl = preset.url; saveBehavior() }
}
function behaviorPayload() { return { persistSelections: Boolean(manager.persistSelections), notifyAppUpdates: manager.notifyAppUpdates !== false, healthcheckUrl: manager.healthcheckUrl || '', healthcheckTimeout: Number(manager.healthcheckTimeout || 0) } }
function saveBehavior(delay: number | Event = 250) {
  try {
    const parsed = new URL((manager.healthcheckUrl || '').trim())
    if (!['http:', 'https:'].includes(parsed.protocol) || !parsed.hostname) throw new Error()
    manager.healthcheckUrl = (manager.healthcheckUrl || '').trim()
  } catch { notify('请输入有效的 HTTP 或 HTTPS 测试地址', true); return }
  behaviorSave.queue(behaviorPayload(), numericDelay(delay, 250))
}
function saveAppUpdatePreference() {
  const next = manager.notifyAppUpdates !== false
  setAppUpdateNoticeEnabled(next)
  behaviorSave.queue(behaviorPayload(), 120)
  if (next) void checkAppUpdateNotice().catch(() => undefined)
}
function saveEnvironment(delay: number | Event = 250) { envSave.queue({ ...proxyForm, port: Number(proxyForm.followMixedPort ? network.mixed.port : proxyForm.port) }, numericDelay(delay, 250)) }
function updateProxyBypass(items: string[]) {
  proxyForm.noProxy = [...new Set(items.map(item => item.trim()).filter(Boolean))].join(',')
  saveEnvironment(120)
}
function addProxyBypass() {
  const additions = proxyBypassInput.value.split(',').map(item => item.trim()).filter(Boolean)
  proxyBypassInput.value = ''
  if (additions.length) updateProxyBypass([...proxyBypassItems.value, ...additions])
}
function proxyBypassKeydown(event: KeyboardEvent) {
  if (event.key !== 'Enter' && event.key !== ',') return
  event.preventDefault()
  addProxyBypass()
}
function removeProxyBypass(index: number) { updateProxyBypass(proxyBypassItems.value.filter((_, itemIndex) => itemIndex !== index)) }

function applyNetwork(value: NetworkSetting, fallbackPort: number) {
  independentMasterReady.value = typeof value.independentListenersEnabled === 'boolean' && Boolean(value.independentListenerScope)
  independentMaster.value = value.independentListenersEnabled === true; independentScope.value = value.independentListenerScope || ''
  proxyAuthentication.value = value.proxyAuthentication || { accounts: [], skipAuthPrefixes: [] }
  const defaults = defaultNetwork()
  controllerHost.value = value.controller?.host
  network.controller.port = value.controller?.port ?? defaults.controller.port
  for (const key of ['mixed', 'socks', 'http', 'redir', 'tproxy'] as const) Object.assign(network[key], defaults[key], value[key] || {})
  network.mixed.port ||= fallbackPort; network.allowLan = Boolean(value.allowLan); network.bindAddress = value.bindAddress || "*"; Object.assign(network.core, defaults.core, value.core || {}); Object.assign(network.tun, defaults.tun, value.tun || {}); tunRouteExcludeText.value = list(network.tun.routeExcludeAddress); network.dnsEnabled = value.dnsEnabled === true; network.dnsOverrideEnabled = value.dnsOverrideEnabled === true; Object.assign(network.dns, structuredClone(defaultDns), value.dns || {}); syncDnsText()
}
async function readSettings<T>(path: string, signal: AbortSignal): Promise<T> {
  const value = await api<T>(path, { signal })
  signal.throwIfAborted()
  return value
}
const resources = createSettingsLoader({
  system: async signal => {
    const sys = await readSettings<SystemStatus>('/api/system/status', signal)
    system.value = sys; selectedCoreMode.value = sys.coreMode === 'external' ? 'external' : 'managed'
  },
  manager: async signal => {
    const settings = await readSettings<ManagerSettings>('/api/settings', signal)
    syncBypassPreference(settings)
    Object.assign(manager, settings, { bypassPageEnabled: settings.bypassPageEnabled === true, healthcheckUrl: settings.healthcheckUrl || healthcheckPresets[0].url })
    setAppUpdateNoticeEnabled(settings.notifyAppUpdates !== false)
  },
  network: async signal => {
    const net = await readSettings<NetworkSettingsResponse>('/api/network/settings?summary=true', signal)
    if (!net.settings) throw new Error(net.error || '读取网络配置失败')
    tunFeatures.value = net.tunFeatures || {}; networkOffline.value = net.offline === true
    applyNetwork(net.settings, Number(system.value.managedMixedPort || 7890))
    tunSupported.value = net.tunCapability?.supported !== false; tunSupportText.value = net.tunCapability?.message || ''
    if (proxyForm.followMixedPort) proxyForm.port = Number(network.mixed.port || 7890)
  },
  environment: async signal => {
    const proxy = await readSettings<ProxyEnvironmentResponse>('/api/system/proxy-environment', signal)
    environment.value = proxy
    const setting = proxy.management?.settings
    Object.assign(proxyForm, { enabled: setting?.enabled !== false, followMixedPort: setting?.followMixedPort !== false, port: Number(setting?.port || network.mixed.port || 7890), noProxy: setting?.noProxy || 'localhost,127.0.0.1,::1', targets: { environment: setting?.targets?.environment !== false, profile: setting?.targets?.profile !== false, bashrc: setting?.targets?.bashrc !== false } })
  },
  update: async signal => {
    applyAppUpdateResult(await readSettings<AppUpdateInfo>('/api/app/update-info', signal))
    if (runtime.value.capabilities.appUpdates) {
      void refreshAppInstall()
      if (appUpdate.value.updateAvailable) void checkAppUpdateNotice().catch(() => undefined)
    }
  },
  logDisplay: signal => loadLogDisplayLimit(signal),
  icons: async signal => {
    const value = await readSettings<AppIconsResponse>('/api/app/icons', signal)
    icons.value = value; selectedIcon.value = value.selected || value.defaultId || 'cat-orbit'
  },
  geo: async signal => {
    const value = await readSettings<GeoStatus>('/api/geo/status', signal)
    geo.value = value; Object.assign(geoForm, { autoUpdate: value.settings?.autoUpdate === true, updateInterval: Number(value.settings?.updateInterval || 24) })
  },
})
const requiredResources = computed(() => settingsResources(open.value, coreTab.value))
const loading = computed(() => requiredResources.value.some(key => resources.state[key].pending || !resources.state[key].ready && !resources.state[key].error))
const error = computed(() => requiredResources.value.map(key => resources.state[key].error).filter(Boolean).join('；'))
async function load(force = true) { await resources.load(requiredResources.value, force) }
watch([open, coreTab], () => { void load(false) })
onBeforeUnmount(resources.dispose)

async function enableControllerDetection() {
  if (manager.controllerAutoDetect !== false) await saveExternalController(true)
}
async function saveExternalController(automatic = false) {
  busy.value = 'controller'
  try {
    await api('/api/settings', jsonRequest('PUT', { controllerAutoDetect: manager.controllerAutoDetect !== false, ...(automatic ? {} : { controller: manager.controller, ...(clearExternalSecret.value ? { clearSecret: true } : externalSecret.value ? { secret: externalSecret.value } : {}) }) }))
    externalSecret.value = ''
    clearExternalSecret.value = false
    secretVisible.value = false
    revealedSecret.value = ''
    await refreshCoreHealth()
    const saved = await api<ManagerSettings>('/api/settings')
    Object.assign(manager, saved)
    notify(automatic ? '已启用自动检测' : '连接设置已保存')
  } catch (cause) { if (automatic) manager.controllerAutoDetect = false; notify(errorMessage(cause), true) }
  finally { busy.value = '' }
}

async function toggleSecretVisibility() {
  if (secretVisible.value) {
    secretVisible.value = false
    revealedSecret.value = ''
    return
  }
  if (!manager.hasSecret || secretLoading.value) return
  secretLoading.value = true
  try {
    const result = await api<{ secret?: string }>('/api/settings/secret', jsonRequest('POST'))
    revealedSecret.value = result.secret || ''
    secretVisible.value = true
  } catch (cause) {
    notify(`读取 Secret 失败：${errorMessage(cause)}`, true)
  } finally {
    secretLoading.value = false
  }
}

async function switchCoreMode() {
  if (busy.value) return
  busy.value = 'core-mode'
  coreModeError.value = ''
  try {
    await api('/api/core/mode', jsonRequest('PUT', { mode: selectedCoreMode.value }))
    notify('切换成功')
  } catch (cause) {
    coreModeError.value = errorMessage(cause)
    notify(coreModeError.value, true)
  } finally {
    await load()
    await refreshCoreHealth().catch(() => undefined)
    busy.value = ''
  }
}

async function chooseIcon(id: string) {
  if (id === selectedIcon.value) return
  busy.value = `icon-${id}`
  try { const result = await api<AppIconsResponse>('/api/app/icon', jsonRequest('PUT', { iconId: id })); selectedIcon.value = result.selected || id; notify('软件图标已保存；刷新 fnOS 桌面并重新打开窗口后生效') }
  catch (cause) { notify(errorMessage(cause), true) }
  finally { busy.value = '' }
}
async function testController() {
  busy.value = 'test'
  try { await behaviorSave.flush(); const result = await api<{ version?: { version?: string } }>('/api/settings/test', { method: 'POST' }); notify(`连接成功：${result.version?.version || 'Mihomo'}`) }
  catch (cause) { notify(errorMessage(cause), true) }
  finally { busy.value = '' }
}
async function retryBootstrap() { busy.value = 'bootstrap'; try { await api('/api/core/bootstrap/retry', { method: 'POST' }); notify('Mihomo Core 已准备完成'); await load() } catch (cause) { notify(errorMessage(cause), true) } finally { busy.value = '' } }
async function checkAppUpdate() {
  busy.value = 'app-update'
  try {
    const result = await checkAppUpdateNotice()
    appUpdate.value = result
    applyAppUpdateResult(result)
    if (!result.sourceConfigured) notify('当前构建未绑定公开 Release 仓库，请通过 fnOS 应用中心或手动 FPK 升级')
    else if (!result.updateAvailable) notify('当前已经是最新版本')
    else notify(`发现新版本 v${latestAppVersion.value}`)
  } catch (cause) { notify(errorMessage(cause), true) }
  finally { busy.value = '' }
}
async function clearAppInstallFailure() {
  const confirmed = appInstall.value.outcomeUnknown === true
  if (confirmed && !confirm(t('请先在飞牛应用中心确认没有正在进行的升级任务。确认后清除上次更新记录？'))) return
  try {
    await clearFailure(confirmed)
    if (appInstall.value.stage === 'idle') await checkAppUpdate()
  } catch (cause) {
    notify(errorMessage(cause), true)
    await refreshAppInstall()
  }
}
function openAppUpdate() {
  const url = appUpdate.value.latest?.asset?.url || appUpdate.value.latest?.htmlUrl
  if (!url) return notify('未找到可用的更新下载地址', true)
  window.open(url, '_blank', 'noopener')
}
async function installAppUpdate() {
  const target = appUpdate.value.latest?.tag
  if (!target || appInstallActive.value || appInstall.value.outcomeUnknown || clearingAppInstall.value) return
  if (appInstall.value.stage === 'error') {
    busy.value = 'app-update'
    try {
      const latest = await checkAppUpdateNotice()
      if (!latest.updateAvailable || latest.latest?.tag !== target) return
    } catch (cause) { notify(errorMessage(cause), true); return }
    finally { busy.value = '' }
  }
  await startAppInstall(target)
}
type CoreUpdateInfo = { updateAvailable?: boolean; currentVersion?: string; canRestartService?: boolean; latest?: { tag?: string } }
const coreUpdateInfo = ref<CoreUpdateInfo | null>(null)
const coreUpdateProgress = ref<CoreUpdateProgress>({})
const restartAfterUpdate = ref(false)
let closeCoreUpdateStream: (() => void) | null = null
async function checkCoreUpdate() {
  if (busy.value) return
  busy.value = 'core-check'
  coreUpdateProgress.value = { stage: 'checking', message: '正在检查更新…' }
  coreUpdateInfo.value = null
  try {
    const result = await api<CoreUpdateInfo>('/api/core/check-update', { method: 'POST' })
    coreUpdateInfo.value = result
    restartAfterUpdate.value = result.canRestartService === true
    coreUpdateProgress.value = { message: result.updateAvailable ? `发现新版本 ${result.latest?.tag || ''}` : '当前已是最新 Mihomo Core' }
  } catch (cause) { coreUpdateProgress.value = { stage: 'error', message: `检查失败：${errorMessage(cause)}` } }
  finally { busy.value = '' }
}
async function installCoreUpdate() {
  if (busy.value || !coreUpdateInfo.value?.updateAvailable) return
  busy.value = 'core-update'
  coreUpdateProgress.value = { active: true, stage: 'checking', message: '正在准备更新…' }
  const operationID = globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`
  closeCoreUpdateStream?.()
  closeCoreUpdateStream = openStatusStream<CoreUpdateProgress>('/api/core/operation/status', progress => {
    if (progress.id === operationID) coreUpdateProgress.value = progress
  })
  try {
    const restart = restartAfterUpdate.value && coreUpdateInfo.value.canRestartService === true
    const updated = await api<{ alreadyLatest?: boolean; release?: { tag?: string } }>('/api/core/update', { ...jsonRequest('POST', { restart }), headers: { 'Content-Type': 'application/json', 'X-Network-Operation': operationID } })
    closeCoreUpdateStream?.(); closeCoreUpdateStream = null
    coreUpdateProgress.value = { stage: 'done', message: updated.alreadyLatest ? '当前已是最新 Mihomo Core' : `已更新到 ${updated.release?.tag || '新版本'}${restart ? '，内核已重启' : '，下次启动内核时生效'}` }
    coreUpdateInfo.value = null
    await load()
    await refreshCoreHealth().catch(() => undefined)
  } catch (cause) {
    closeCoreUpdateStream?.(); closeCoreUpdateStream = null
    const latest = await api<CoreUpdateProgress>('/api/core/operation/status').catch(() => null)
    coreUpdateProgress.value = coreUpdateFailure(coreUpdateProgress.value, latest, operationID, errorMessage(cause))
  } finally { busy.value = '' }
}
async function setCoreRunning(running: boolean) {
  if (busy.value || system.value.mode !== 'managed') return
  coreModeError.value = ''
  busy.value = running ? 'core-start' : 'core-stop'
  try {
    await api(running ? '/api/core/start' : '/api/core/stop', { method: 'POST' })
    notify(running ? '托管 Core 已启动' : '托管 Core 已停止，管理页面仍可使用')
  } catch (cause) { coreModeError.value = errorMessage(cause); notify(coreModeError.value, true) }
  finally {
    await load()
    await refreshCoreHealth().catch(() => undefined)
    busy.value = ''
  }
}

async function restartCore() {
  if (system.value.mode !== 'managed' || system.value.canRestartService !== true) return
  if (!confirm(t('确定要重启 Mihomo Core 吗？重启期间代理连接会短暂中断。'))) return
  coreModeError.value = ''
  busy.value = 'core-restart'
  try {
    await api('/api/core/restart', { method: 'POST' })
    notify('Mihomo Core 已重启')
    await load()
  } catch (cause) { coreModeError.value = errorMessage(cause); notify(coreModeError.value, true) }
  finally { busy.value = '' }
}
function clearGeoMessageTimer() {
  if (geoMessageTimer) clearTimeout(geoMessageTimer)
  geoMessageTimer = null
}
function setGeoOperation(state: typeof geoState.value, message: string, dismiss = false) {
  clearGeoMessageTimer()
  geoState.value = state
  geoMessage.value = message
  if (!dismiss) return
  geoMessageTimer = setTimeout(() => {
    geoState.value = 'idle'
    geoMessage.value = ''
    geoMessageTimer = null
  }, 3000)
}
onBeforeUnmount(() => {
  closeCoreUpdateStream?.()
  closeTunProgressStream?.()
  clearGeoMessageTimer()
})
function applyGeoStatus(value: GeoStatus) {
  geo.value = value
  Object.assign(geoForm, { autoUpdate: value.settings?.autoUpdate === true, updateInterval: Number(value.settings?.updateInterval || 24) })
}
async function saveGeoSettings() {
  if (geo.value.readOnly || !geo.value.canUpdate || geoBusy.value) return
  geoBusy.value = 'settings'; setGeoOperation('saving', '正在备份配置 → Mihomo 校验 → 安全应用 → 确认运行状态…')
  try {
    const result = await api<GeoStatus>('/api/geo/settings', jsonRequest('PUT', { autoUpdate: geoForm.autoUpdate, updateInterval: Number(geoForm.updateInterval) }))
    applyGeoStatus(result); setGeoOperation('success', 'GEO 自动更新设置已校验、应用并持久保存', true)
    notify('GEO 自动更新设置已生效')
  } catch (cause) { setGeoOperation('error', `设置未生效，已保持原配置：${errorMessage(cause)}`, true); notify(errorMessage(cause), true) }
  finally { geoBusy.value = '' }
}
async function downloadGeoAsset(asset: GeoAsset) {
  if (asset.present || geo.value.readOnly || !geo.value.canUpdate || geoBusy.value) return
  const key = String(asset.key || '')
  geoBusy.value = `download-${key}`; setGeoOperation('updating', `正在下载并校验 ${asset.label || key}…`)
  try {
    const result = await api<GeoStatus>('/api/geo/download', jsonRequest('POST', { key }))
    applyGeoStatus(result)
    const downloaded = result.assets?.find(item => item.key === key)
    if (!downloaded?.present) throw new Error(`${asset.label || key} 下载完成，但未检测到文件`)
    setGeoOperation('success', `${asset.label || key} 已下载并校验完成`, true)
    notify(`${asset.label || key} 下载完成`)
  } catch (cause) {
    setGeoOperation('error', `${asset.label || key} 下载失败：${errorMessage(cause)}`, true); notify(errorMessage(cause), true)
  } finally { geoBusy.value = '' }
}
async function updateGeoData() {
  if (!geo.value.canUpdate || geoBusy.value) return
  geoBusy.value = 'update'; setGeoOperation('updating', '正在请求 Mihomo 下载并安全替换 GEO 数据库…')
  try {
    const result = await api<GeoStatus>('/api/geo/update', { method: 'POST' })
    applyGeoStatus(result); setGeoOperation('success', 'GeoIP、GeoSite、Country MMDB 与 ASN MMDB 更新完成', true)
    notify('GEO 数据更新成功')
  } catch (cause) { setGeoOperation('error', `GEO 数据更新失败：${errorMessage(cause)}`, true); notify(errorMessage(cause), true) }
  finally { geoBusy.value = '' }
}
async function initialize() {
  if (!categories.value.some(category => category.key === open.value)) open.value = 'core'
  await load(false)
}
function refreshLogDisplayOnFocus() { if (open.value === 'behavior') void loadLogDisplayLimit().catch(() => {}) }
onMounted(() => { void initialize(); window.addEventListener('focus', refreshLogDisplayOnFocus) })
onBeforeUnmount(() => window.removeEventListener('focus', refreshLogDisplayOnFocus))
</script>

<template>
  <Teleport defer to="#page-title-meta">
    <SettingsSearch :entries="settingSearchEntries" @select="revealSetting" />
  </Teleport>

  <div class="settings-home settings-compact">
      <Teleport defer to="#page-navigation">
      <div class="settings-category-tabs" role="tablist" :aria-label="t('设置')">
        <button v-for="(category, index) in categories" :id="`settings-tab-${category.key}`" :key="category.key" type="button" role="tab" :aria-selected="open === category.key" :aria-controls="`settings-panel-${category.key}`" :tabindex="open === category.key ? 0 : -1" @click="selectSection(category.key)" @keydown="navigateCategory($event, index)">
          {{ t(categoryLabels[category.key]) }}<span v-if="category.key === 'update' && appUpdateAvailable" class="update-notice-dot" :aria-label="t('有新版本')" />
        </button>
      </div>
      </Teleport>
      <div class="settings-tab-content">
        <template v-for="category in categories" :key="category.key">
        <div v-if="open === category.key" :id="`settings-panel-${category.key}`" class="settings-category-panel" role="tabpanel" :aria-labelledby="`settings-tab-${category.key}`" tabindex="0">
            <div v-if="category.key === 'core'" class="core-tabs" role="tablist" :aria-label="t('Mihomo Core 设置')">
              <button v-for="(tab, index) in coreTabs" :id="`core-tab-${tab.key}`" :key="tab.key" type="button" role="tab" :aria-selected="coreTab === tab.key" :aria-controls="`core-panel-${tab.key}`" :tabindex="coreTab === tab.key ? 0 : -1" @click="coreTab = tab.key" @keydown="navigateCoreTab($event, index)">{{ t(tab.label) }}</button>
            </div>
          <AsyncState :loading="loading" :error="t(error)">
          <div v-if="category.key === 'network'" class="settings-accordion-panel network-card"><p v-if="networkOffline" class="hint">{{ t("Core 已停止，当前编辑的是托管启动配置；修改会自动保存，完成后请启动内核。") }}</p><p v-if="network.mixed.enabled" id="mixed-port-hint" class="port-dependency-note">{{ t("混合代理已同时提供 HTTP 与 SOCKS5 服务。要编辑其他入站端口，请先关闭混合代理。") }}</p><div class="network-columns"><section class="network-port-section"><h2>{{ t("代理端口") }}</h2><div class="port-list"><PortRow id="netController" v-model="network.controller" title="Controller API" :description="t('Mihomo 管理接口')" locked @change="saveNetwork('controller')">
              <ControllerListenAddress v-if="controllerHost !== undefined" :host="controllerHost" :busy="netState === 'pending' || netState === 'saving'" :save="host => saveListenAddress({ controller: { host } })" />
            </PortRow><PortRow id="netMixed" v-model="network.mixed" :title="t('混合代理端口')" :description="t('同时接受 HTTP 与 SOCKS5 代理')" @change="saveNetwork('mixed')" /><PortRow id="netSocks" v-model="network.socks" :title="t('SOCKS5 代理端口')" :description="t('单独提供 SOCKS5 入站')" :disabled="network.mixed.enabled" @change="saveNetwork('socks')" /><PortRow id="netHttp" v-model="network.http" :title="t('HTTP(S) 代理端口')" :description="t('单独提供 HTTP CONNECT/HTTP 代理')" :disabled="network.mixed.enabled" @change="saveNetwork('http')" /><PortRow id="netRedir" v-model="network.redir" :title="t('Redir 透明代理端口')" :description="t('Linux TCP REDIRECT 入站')" :disabled="network.mixed.enabled" @change="saveNetwork('redir')" /><PortRow id="netTproxy" v-model="network.tproxy" :title="t('TProxy 透明代理端口')" :description="t('Linux TPROXY TCP/UDP 入站')" :disabled="network.mixed.enabled" @change="saveNetwork('tproxy')" /></div></section><section class="network-option-section"><h2>{{ t("连接选项") }}</h2><div class="network-options"><IndependentListeners :busy="authSaving || netState === 'pending' || netState === 'saving'" :model-value="independentMaster" :ready="independentMasterReady" :save-enabled="saveIndependentMaster" @update:model-value="independentMaster = $event" /><ProxyAuthenticationSettings :model-value="proxyAuthentication" :busy="authSaving || netState === 'pending' || netState === 'saving'" :load="loadProxyAuthentication" :save="saveProxyAuthentication" /><ProxyBindAddress :model-value="network.bindAddress" v-model:allow-lan="network.allowLan" :busy="netState === 'pending' || netState === 'saving'" :save="address => saveListenAddress({ bindAddress: address })" @lan-change="saveNetwork('allowLan')" /><SettingToggle data-setting="setting-network-core-ipv6" v-model="network.core.ipv6" :title="t('全局 IPv6')" :description="t('允许 Mihomo 接收和处理 IPv6 流量')" @change="saveNetwork('ipv6')" /><SettingToggle data-setting="setting-network-core-unifiedDelay" v-model="network.core.unifiedDelay" :title="t('统一延迟')" :description="t('使用统一 RTT 算法，使不同协议的测速更便于比较')" @change="saveNetwork('unifiedDelay')" /></div></section></div><div class="dns-autosave-state" :class="netState" role="status" aria-live="polite">{{ t(netMessage) }}</div></div>

          <div v-else-if="category.key === 'tun'" class="settings-accordion-panel tun-card" :class="{ 'tun-on': network.tun.enabled }">
            <div class="section-head">
              <div class="tun-section-heading">
                <div class="tun-section-title-row"><h2>{{ t("TUN 详细设置") }}</h2><span v-if="tunSwitching" class="dashboard-tun-progress settings-tun-progress" role="status" aria-live="polite"><i aria-hidden="true" /><span>{{ t(tunProgress) }}</span></span></div>
                <p>{{ t(runtime.platform === 'linux' ? '接管 Linux 主机流量；首页可以快速开关' : runtime.platform === 'docker' ? '接管当前部署网络范围内的流量；首页可以快速开关' : '接管 NAS 系统流量；首页可以快速开关，这里配置完整参数') }}</p>
              </div>
              <div class="tun-master"><span :class="network.tun.enabled ? 'good-text' : 'muted-text'">{{ t(tunSwitching ? (network.tun.enabled ? '正在开启' : '正在关闭') : network.tun.enabled ? '已开启' : '已关闭') }}</span><label class="switch large"><input v-model="network.tun.enabled" type="checkbox" :disabled="tunSwitching || coordinatedTunBusy || netState === 'pending' || netState === 'saving' || (!tunSupported && !network.tun.enabled)" @change="toggleTunSetting"><span /></label></div>
            </div>
            <TunDiagnosticsPanel :busy="tunSwitching || coordinatedTunBusy || netState === 'pending' || netState === 'saving'" :supported="tunSupported" :capability-text="tunSupportText" @capability="value => { tunSupported = value.supported === true; tunSupportText = value.message || '' }">
              <TunRuntimeStatus />
            </TunDiagnosticsPanel>
            <div class="tun-main-grid">
              <TunStackFields v-model:stack="network.tun.stack" v-model:congestion-controller="network.tun.congestionController" :features="tunFeatures" :disabled="tunSwitching || coordinatedTunBusy || (!tunSupported && !networkOffline)" @change="saveTunSettings" />
              <div class="field">
                <div class="field-label-row"><label for="settings-tun-mtu">MTU</label><HelpPopover label="MTU"><strong>{{ t("单个网络数据包的最大传输尺寸") }}</strong><span>{{ t("默认值为") }} <b>1500</b>{{ t("，与常见以太网环境一致，优先保证兼容性。") }}</span><span>{{ t("如果 VPN、PPPoE 或多层隧道下仍出现部分网站打不开或连接卡顿，可尝试调整为") }} <b>1400</b>。</span></HelpPopover></div>
                <input id="settings-tun-mtu" v-model.number="network.tun.mtu" type="number" min="1280" max="65535" :disabled="tunSwitching || coordinatedTunBusy || (!tunSupported && !networkOffline)" @change="saveTunSettings('mtu')">
              </div>
            </div>
            <div class="tun-option-grid"><SettingToggle data-setting="setting-network-tun-autoRoute" v-model="network.tun.autoRoute" :title="t('自动路由')" :description="t('自动把系统流量路由到 TUN')" :disabled="tunSwitching || coordinatedTunBusy || (!tunSupported && !networkOffline)" @change="saveTunSettings('autoRoute')" /><SettingToggle data-setting="setting-network-tun-autoRedirect" v-model="network.tun.autoRedirect" title="Auto Redirect" :description="t('Linux 自动配置 nftables/iptables TCP 重定向')" :disabled="tunSwitching || coordinatedTunBusy || (!tunSupported && !networkOffline) || !network.tun.autoRoute" @change="saveTunSettings('autoRedirect')" /><SettingToggle data-setting="setting-network-tun-autoDetectInterface" v-model="network.tun.autoDetectInterface" :title="t('自动检测出口网卡')" :description="t('自动选择实际的外网出口接口')" :disabled="tunSwitching || coordinatedTunBusy || (!tunSupported && !networkOffline)" @change="saveTunSettings('autoDetectInterface')" /><SettingToggle data-setting="setting-network-tun-dnsHijack" v-model="network.tun.dnsHijack" :title="t('DNS 劫持')" :description="t('劫持 UDP/TCP 53 到 Mihomo DNS 模块')" :disabled="tunSwitching || coordinatedTunBusy || (!tunSupported && !networkOffline)" @change="saveTunSettings('dnsHijack')" /><SettingToggle data-setting="setting-network-tun-strictRoute" v-model="network.tun.strictRoute" :title="t('严格路由')" :description="t('减少流量/DNS 泄漏；复杂网络可能影响其他虚拟网卡')" :disabled="tunSwitching || coordinatedTunBusy || (!tunSupported && !networkOffline)" @change="saveTunSettings('strictRoute')" /></div>
            <div class="field tun-route-exclude">
              <div class="field-label-row"><label for="settings-tun-route-exclude">{{ t("排除自定义网段") }}</label><HelpPopover :label="t('排除自定义网段')"><strong>{{ t("让指定目标网段绕过 TUN 自动路由") }}</strong><span>{{ t("仅在开启“自动路由”时生效，适合局域网、VPN 和其他虚拟网络。") }}</span><span>{{ t("仅支持 IPv4/IPv6 CIDR，每行填写一个。") }}</span></HelpPopover></div>
              <textarea id="settings-tun-route-exclude" v-model="tunRouteExcludeText" placeholder="192.168.0.0/16&#10;10.0.0.0/8&#10;fc00::/7" :disabled="tunSwitching || coordinatedTunBusy || (!tunSupported && !networkOffline) || !network.tun.autoRoute" @change="saveTunSettings('routeExcludeAddress', 80)" @input="saveTunSettings('routeExcludeAddress', 1000)" />
              <span class="field-note">{{ t("每行一个 IPv4/IPv6 CIDR；留空表示不额外排除。") }}</span>
            </div>
            <div v-if="network.tun.enabled && network.tun.dnsHijack && !network.dnsEnabled" class="tun-capability warn"><strong>DNS</strong><span>{{ t("DNS 劫持需要先启用 Mihomo DNS，请在 DNS 设置中启用并应用。") }}</span></div>
            <div class="tun-note"><strong>{{ t("注意") }}</strong><span>{{ t(runtime.platform === 'linux' ? 'TUN 会修改 Linux 主机的系统路由与 DNS 流向。' : runtime.platform === 'docker' ? 'TUN 修改所在网络命名空间的路由。Host 网络下作用于宿主；Bridge 网络下作用于容器。' : 'TUN 会修改 fnOS 的系统路由与 DNS 流向。') }}{{ t("默认关闭；配置不可用时可能影响访问互联网。") }}</span></div>
          </div>

          <div v-else-if="category.key === 'dns'" class="settings-accordion-panel dns-settings-panel" :class="{ 'dns-on': network.dnsOverrideEnabled }">
            <div class="dns-overview"><div><strong>{{ t("DNS 覆写") }}</strong><span>{{ t("默认关闭；关闭时只保存 DNS 模板，不写入当前启动配置") }}</span></div><label class="switch large"><input v-model="network.dnsOverrideEnabled" type="checkbox" @change="saveDns(120)"><span /></label></div>
            <div class="dns-tabs" role="tablist" :aria-label="t('DNS 设置')">
              <button v-for="(tab, index) in dnsTabs" :id="`dns-tab-${tab.key}`" :key="tab.key" type="button" role="tab" :aria-selected="dnsTab === tab.key" :aria-controls="`dns-panel-${tab.key}`" :tabindex="dnsTab === tab.key ? 0 : -1" @click="dnsTab = tab.key" @keydown="navigateDnsTab($event, index)">{{ t(tab.label) }}</button>
            </div>
            <div class="dns-tab-panels">
              <div v-show="dnsTab === 'basic'" id="dns-panel-basic" class="dns-tab-panel" role="tabpanel" aria-labelledby="dns-tab-basic">
                <div class="dns-field-grid"><div class="field"><label for="dns-listen">{{ t("DNS 监听地址") }}</label><input id="dns-listen" v-model="network.dns.listen" class="mono" @change="saveDns(80)"></div><div class="field"><label data-setting="dns-enhancedMode" class="field-control-label">{{ t("增强模式") }}<AppSelect :aria-label="t('增强模式')" v-model="network.dns.enhancedMode" @change="saveDns(180)" :options="[{ value: 'fake-ip', label: 'Fake IP' }, { value: 'redir-host', label: 'Redir Host' }]" /></label></div><div class="field"><label for="dns-fake-ip-range">{{ t("Fake IP IPv4 范围") }}</label><input id="dns-fake-ip-range" v-model="network.dns.fakeIpRange" class="mono" @change="saveDns(80)"></div><div class="field"><label for="dns-fake-ip-range6">{{ t("Fake IP IPv6 范围") }}</label><input id="dns-fake-ip-range6" v-model="network.dns.fakeIpRange6" class="mono" @change="saveDns(80)"></div><div class="field"><label data-setting="dns-fakeIpFilterMode" class="field-control-label">{{ t("Fake IP 过滤模式") }}<AppSelect :aria-label="t('Fake IP 过滤模式')" v-model="network.dns.fakeIpFilterMode" @change="saveDns(180)" :options="[{ value: 'blacklist', label: (t('黑名单')) }, { value: 'whitelist', label: (t('白名单')) }, { value: 'rule', label: (t('规则模式')) }]" /></label></div></div>
                <div class="dns-toggle-grid"><SettingToggle data-setting="setting-network-dns-enable" v-model="network.dns.enable" :title="t('启用 DNS')" :description="t('写入覆写配置时启用 Mihomo DNS')" @change="saveDns(120)" /><SettingToggle data-setting="setting-network-dns-ipv6" v-model="network.dns.ipv6" :title="t('IPv6 DNS 解析')" :description="t('是否返回 AAAA 记录；与全局 IPv6 开关不同')" @change="saveDns(180)" /><SettingToggle data-setting="setting-network-dns-preferH3" v-model="network.dns.preferH3" :title="t('优先使用 HTTP/3')" :description="t('DoH 优先尝试 HTTP/3')" @change="saveDns(180)" /><SettingToggle data-setting="setting-network-dns-respectRules" v-model="network.dns.respectRules" :title="t('DNS 遵循路由规则')" :description="t('需要配置代理节点 DNS，避免解析循环')" @change="saveDns(180)" /><SettingToggle data-setting="setting-network-dns-useHosts" v-model="network.dns.useHosts" :title="t('使用配置 Hosts')" :description="t('使用 Mihomo 配置中的 hosts 映射')" @change="saveDns(180)" /><SettingToggle data-setting="setting-network-dns-useSystemHosts" v-model="network.dns.useSystemHosts" :title="t('使用系统 Hosts')" :description="t(runtime.platform === 'linux' ? '读取 Linux 主机的 hosts 文件' : runtime.platform === 'docker' ? '读取容器内 hosts 文件' : '读取 fnOS 的系统 hosts 文件')" @change="saveDns(180)" /><SettingToggle data-setting="setting-network-dns-directNameserverFollowPolicy" v-model="network.dns.directNameserverFollowPolicy" :title="t('直连 DNS 遵循策略')" :description="t('直连域名解析遵循 nameserver-policy')" @change="saveDns(180)" /></div>
              </div>
              <div v-show="dnsTab === 'servers'" id="dns-panel-servers" class="dns-tab-panel dns-text-grid" role="tabpanel" aria-labelledby="dns-tab-servers"><div v-for="field in dnsServerFields" :key="field.key" class="field"><label :for="`dns-server-${field.key}`">{{ t(field.label) }}</label><textarea :id="`dns-server-${field.key}`" v-model="dnsText[field.key]" class="dns-list-input mono" @change="saveDns(80)" @input="saveDns(1000)" /></div></div>
              <div v-show="dnsTab === 'fake-ip'" id="dns-panel-fake-ip" class="dns-tab-panel dns-text-grid" role="tabpanel" aria-labelledby="dns-tab-fake-ip"><div class="field"><label for="dns-fake-ip-filter">{{ t("Fake IP 过滤") }}</label><textarea id="dns-fake-ip-filter" v-model="dnsText.fakeIpFilter" class="dns-list-input mono" @change="saveDns(80)" @input="saveDns(1000)" /></div><div class="field"><label for="dns-nameserver-policy">{{ t("域名服务器策略") }}</label><textarea id="dns-nameserver-policy" v-model="dnsText.nameserverPolicy" class="dns-list-input mono" placeholder="+.example.com = server1; server2" @change="saveDns(80)" @input="saveDns(1000)" /></div></div>
              <div v-show="dnsTab === 'fallback'" id="dns-panel-fallback" class="dns-tab-panel" role="tabpanel" aria-labelledby="dns-tab-fallback"><div class="dns-toggle-grid single"><SettingToggle data-setting="setting-network-dns-fallbackGeoip" v-model="network.dns.fallbackGeoip" :title="t('启用 GeoIP 过滤')" :description="t('结果不属于指定国家时采用 fallback')" @change="saveDns(180)" /></div><div class="dns-field-grid dns-fallback-fields"><div class="field full dns-country-code-row"><label for="dns-fallback-geoip-code">{{ t("GeoIP 国家代码") }}</label><input id="dns-fallback-geoip-code" v-model="network.dns.fallbackGeoipCode" maxlength="2" @change="saveDns(80)"></div><div class="field"><label for="dns-fallback-ip-cidr">{{ t("污染结果 IP CIDR") }}</label><textarea id="dns-fallback-ip-cidr" v-model="dnsText.fallbackIpCidr" class="dns-list-input mono" @change="saveDns(80)" @input="saveDns(1000)" /></div><div class="field"><label for="dns-fallback-domain">{{ t("直接使用 fallback 的域名") }}</label><textarea id="dns-fallback-domain" v-model="dnsText.fallbackDomain" class="dns-list-input mono" @change="saveDns(80)" @input="saveDns(1000)" /></div></div></div>
              <div v-show="dnsTab === 'hosts'" id="dns-panel-hosts" class="dns-tab-panel" role="tabpanel" aria-labelledby="dns-tab-hosts"><div class="field"><label for="dns-hosts">Hosts</label><textarea id="dns-hosts" v-model="dnsText.hosts" class="dns-list-input mono" placeholder="example.com = 1.1.1.1; 2.2.2.2" @change="saveDns(80)" @input="saveDns(1000)" /></div></div>
            </div>
            <Teleport defer to="#page-footer">
              <div class="dns-savebar"><div><div class="dns-autosave-state" :class="netState" role="status" aria-live="polite">{{ t(dnsStatus) }}</div><div class="hint">{{ t("开启后自动备份、校验并应用；Controller 无法恢复时由后端自动回滚。") }}</div></div><div class="actions"><a class="ghost btn small" href="#config">{{ t("查看原始配置") }}</a><button class="ghost small" @click="resetDns">{{ t("恢复默认值") }}</button></div></div>
            </Teleport>
          </div>

          <div v-else-if="category.key === 'advanced'" class="settings-accordion-panel proxy-env-card"><div v-if="environment.error" class="local-warning">{{ t("读取系统代理环境失败：") }}{{ t(environment.error) }}</div><div class="proxy-env-manage"><div v-if="!proxyAvailable" class="local-warning">{{ t("Root Helper 不可用，当前只能查看环境变量，无法修改系统文件。") }}</div><div class="proxy-env-manage-grid"><SettingToggle data-setting="setting-proxyForm-enabled" v-model="proxyForm.enabled" :title="t('启用代理环境变量')" :description="t('关闭时仅移除本应用管理的配置块')" :disabled="!proxyAvailable" @change="saveEnvironment(120)" /><SettingToggle data-setting="setting-proxyForm-followMixedPort" v-model="proxyForm.followMixedPort" :title="t('自动跟随 Mixed Port')" :description="t('端口变化时自动同步')" :disabled="!proxyAvailable" @change="saveEnvironment(120)" /><div class="field proxy-env-no-proxy"><label for="proxy-bypass-input">{{ t("代理绕过设置") }}</label><div class="system-proxy-bypass-editor" :class="{ disabled: !proxyAvailable }"><span v-for="(item, index) in proxyBypassItems" :key="item" class="system-proxy-bypass-tag">{{ item }}<button type="button" :aria-label="t(`移除 ${item}`)" :disabled="!proxyAvailable" @click="removeProxyBypass(index)">×</button></span><input id="proxy-bypass-input" v-model="proxyBypassInput" :disabled="!proxyAvailable" :aria-label="t('添加代理绕过地址')" :placeholder="t('输入域名、IP 或 CIDR，按回车添加')" @keydown="proxyBypassKeydown" @blur="addProxyBypass"></div><small>{{ t("保存为 NO_PROXY；多个条目会以英文逗号分隔。") }}</small></div></div><div class="proxy-env-target-title">{{ t("应用范围") }}</div><div class="proxy-env-target-grid"><SettingToggle data-setting="setting-proxyForm-targets-environment" v-model="proxyForm.targets.environment" :title="t('系统登录环境')" description="/etc/environment" :disabled="!proxyAvailable" @change="saveEnvironment(120)" /><SettingToggle data-setting="setting-proxyForm-targets-profile" v-model="proxyForm.targets.profile" :title="t('登录 Shell')" description="/etc/profile" :disabled="!proxyAvailable" @change="saveEnvironment(120)" /><SettingToggle data-setting="setting-proxyForm-targets-bashrc" v-model="proxyForm.targets.bashrc" :title="t('Bash 交互环境')" description="/etc/bash.bashrc" :disabled="!proxyAvailable" @change="saveEnvironment(120)" /></div><div class="hint proxy-env-manage-note">{{ t("修改前由后端自动备份原文件；关闭后只移除 Clash for fnos 管理块。新值主要对新登录会话生效。") }}</div></div><div class="proxy-env-divider"><span>{{ t("当前检测结果") }}</span></div><div class="proxy-env-files"><div v-for="file in environment.files || []" :key="file.path" class="proxy-env-source"><div class="proxy-env-source-head"><strong class="mono">{{ file.path || '--' }}</strong><span class="proxy-env-status" :class="file.variables?.length ? 'active' : ''">{{ t(!file.exists ? '不存在' : file.readable === false ? '不可读' : file.variables?.length ? '已检测到代理设置' : '未设置') }}</span></div><div v-if="file.error" class="proxy-env-error">{{ t(file.error) }}</div><div v-else class="proxy-env-vars"><div v-for="variable in file.variables || []" :key="`${variable.key}-${variable.line}`" class="proxy-env-var"><span class="mono proxy-env-key">{{ variable.key }}</span><span class="mono proxy-env-value">{{ variable.value }}</span><span v-if="variable.line" class="proxy-env-line">L{{ t(variable.line) }}</span></div><span v-if="!file.variables?.length" class="proxy-env-empty">{{ t("未设置代理环境变量") }}</span></div></div></div><div class="dns-autosave-state" :class="envState">{{ t(envMessage) }}</div></div>

          <div v-else-if="category.key === 'core'" class="settings-accordion-panel update-panel" id="core-settings">
            <div v-show="coreTab === 'manage'" id="core-panel-manage" role="tabpanel" aria-labelledby="core-tab-manage">
            <div class="core-status-card">
            <div class="update-row core-update-row">
              <div class="update-row-copy">
                <h2>Mihomo Core</h2>
              </div>
              <div class="update-row-facts" :aria-label="t('Mihomo Core 版本信息')">
                <strong>{{ system.currentVersion || system.controllerVersion?.version || '--' }}</strong>
                <span class="update-meta">{{ t(system.mode === 'managed' ? 'Manager 托管' : system.mode === 'external' ? '本机 Core' : '自动检测') }}</span>
              <HelpPopover :label="t('Mihomo Core')" :trigger-text="t('查看详情')">
                <span>{{ t('二进制') }}</span><strong class="mono core-detail-path">{{ system.binaryPath || '--' }}</strong>
                <span>{{ t('启动配置') }}</span><strong class="mono core-detail-path">{{ system.configPath || '--' }}</strong>
              </HelpPopover>
              </div>
              <div class="update-row-actions">
                <button v-if="system.bootstrap?.state === 'error'" :disabled="busy === 'bootstrap'" @click="retryBootstrap">{{ t("重新检测并启用") }}</button>
                <button v-if="system.canRestartService !== true" class="ghost" :disabled="Boolean(busy) || system.mode !== 'managed' || system.available === false" :title="t(system.mode === 'external' ? '外部 Core 请通过原有服务启动' : '启动 Manager 托管的 Mihomo Core')" @click="setCoreRunning(true)">{{ t(busy === 'core-start' ? '正在启动…' : '启动内核') }}</button>
                <button v-else class="ghost" :disabled="Boolean(busy) || system.mode !== 'managed'" :title="t('停止托管 Core，管理页面保持可用')" @click="setCoreRunning(false)">{{ t(busy === 'core-stop' ? '正在停止…' : '停止内核') }}</button>
                <button class="ghost" :disabled="Boolean(busy) || system.mode !== 'managed' || system.canRestartService !== true" :title="t(system.mode === 'external' ? '外部 Core 请通过原有服务重启' : system.canRestartService !== true ? '当前没有可重启的托管 Core' : '重启 Manager 托管的 Mihomo Core')" @click="restartCore">{{ t(busy === 'core-restart' ? '正在重启…' : '重启内核') }}</button>
                <button class="ghost" :disabled="Boolean(busy)" @click="checkCoreUpdate">{{ t(busy === 'core-check' ? '检查中…' : busy === 'core-update' ? '更新中…' : '检查更新') }}</button>
              </div>
            </div>

            <div v-if="coreUpdateProgress.message" class="core-update-status" :class="coreUpdateProgress.stage" role="status" aria-live="polite">
              <div class="core-update-status-head"><strong>{{ t(coreUpdateProgress.message) }}</strong><span v-if="(coreUpdateProgress.stage === 'downloading' || coreUpdateProgress.stage === 'error') && coreUpdateProgress.progress != null">{{ t("下载") }} {{ t(coreUpdateProgress.progress) }}%</span></div>
              <progress v-if="coreUpdateProgress.active || (coreUpdateProgress.stage === 'error' && coreUpdateProgress.progress != null)" :value="['downloading', 'error'].includes(coreUpdateProgress.stage || '') ? coreUpdateProgress.progress : undefined" max="100" :aria-label="t('内核更新进度')" />
              <div v-if="coreUpdateProgress.downloadedBytes" class="core-download-facts">{{ t("已下载") }} {{ t(formatBytes(coreUpdateProgress.downloadedBytes)) }}<template v-if="coreUpdateProgress.totalBytes"> / {{ t(formatBytes(coreUpdateProgress.totalBytes)) }}</template><span v-if="coreUpdateProgress.attempt"> {{ t("· 第") }} {{ t(coreUpdateProgress.attempt) }}/{{ t(coreUpdateProgress.maxAttempts || 3) }} {{ t("次尝试") }}</span></div>
              <div v-if="coreUpdateInfo?.updateAvailable && busy !== 'core-update'" class="core-update-options">
                <label v-if="coreUpdateInfo.canRestartService" class="core-check"><input v-model="restartAfterUpdate" type="checkbox" :disabled="Boolean(busy)"> {{ t("更新后重启内核") }}</label>
                <span class="hint">{{ t(restartAfterUpdate ? '重启期间代理连接会短暂中断。' : '更新文件，下次启动内核时生效。') }}</span>
                <button :disabled="Boolean(busy)" @click="installCoreUpdate">{{ t(coreUpdateProgress.stage === 'error' ? '重试更新' : '更新内核') }}</button>
              </div>
            </div>

            </div>
            <div class="settings-accordion-subsection core-mode-section">
              <div class="core-mode-row">
                <div class="section-head"><div><h2 id="core-mode-label">{{ t("Core 运行方式") }}</h2></div></div>
                <div class="core-mode-controls">
                  <AppSelect id="core-mode" v-model="selectedCoreMode" aria-labelledby="core-mode-label" :disabled="Boolean(busy)" :options="[{ value: 'managed', label: (t('Manager 托管')) }, ...(runtime.capabilities.externalCore ? [{ value: 'external', label: (t('外部 Mihomo')) }] : [])]" />
                  <button :disabled="Boolean(busy) || system.available === false" @click="switchCoreMode">{{ t(busy === 'core-mode' ? '正在切换…' : '应用') }}</button>
                </div>
              </div>
            <p class="hint">{{ t(runtime.platform === 'linux' ? '由应用管理 Linux 主机上的 Mihomo 启动、停止和更新。' : runtime.platform === 'docker' ? '由应用管理容器内 Mihomo 的启动、停止和更新。' : '托管：由应用管理内核启停。外部：连接本机已有 Mihomo，并停止托管内核。') }}</p>
            <div v-if="coreModeError || system.bootstrap?.error" class="local-warning">{{ t(coreModeError || system.bootstrap?.error) }}</div>
            <PortConflictHelp :managed="system.mode === 'managed'" @updated="load" :error="t(coreModeError || system.bootstrap?.error || '')" />
            <div class="core-startup-preference">
              <div class="setting-toggle">
                <div class="field-label-row persist-selections-label"><label for="persist-selections"><strong>{{ t('重启 Core 后恢复策略组选择') }}</strong></label><HelpPopover :label="t('重启 Core 后恢复策略组选择')"><span>{{ t('恢复“代理节点”页面中仍然有效的手动策略组选择。') }}</span></HelpPopover></div>
                <span class="switch"><input id="persist-selections" v-model="manager.persistSelections" type="checkbox" @change="saveBehavior(120)"><span /></span>
              </div>
              <div class="dns-autosave-state" :class="behaviorState">{{ t(behaviorMessage) }}</div>
            </div>
            </div>
            </div>
            <div v-show="coreTab === 'connection'" id="core-panel-connection" role="tabpanel" aria-labelledby="core-tab-connection">
            <div class="settings-accordion-subsection core-connection-section">
              <div class="core-mode-row">
                <div class="section-head"><div><div class="connection-title"><h2>{{ t("连接设置") }}</h2><span v-if="system.coreMode !== 'external'" class="auto-detected">{{ t("自动管理") }}</span></div></div></div>
                <div class="core-mode-controls">
                  <label v-if="system.coreMode === 'external'" class="core-check"><input v-model="manager.controllerAutoDetect" type="checkbox" :disabled="Boolean(busy)" @change="enableControllerDetection"> {{ t("自动检测") }}</label>
                  <button class="ghost" :disabled="Boolean(busy)" @click="testController">{{ t(busy === 'test' ? '测试中…' : '测试连接') }}</button>
                </div>
              </div>
              <template v-if="system.coreMode === 'external' && manager.controllerAutoDetect === false">
                <div class="form-grid core-connection-fields">
                  <div class="field"><label for="external-controller">{{ t("Controller 地址") }}</label><input id="external-controller" v-model="manager.controller" placeholder="http://127.0.0.1:9090"></div>
                  <div class="field"><label for="external-secret">Secret</label><input id="external-secret" v-model="externalSecret" type="password" autocomplete="new-password" :placeholder="t('留空保留已有 Secret')" :disabled="clearExternalSecret"></div>
                </div>
                <div class="core-connection-footer"><label class="core-check"><input v-model="clearExternalSecret" type="checkbox"> {{ t("清除已保存的 Secret") }}</label><button :disabled="Boolean(busy)" @click="saveExternalController()">{{ t(busy === 'controller' ? '保存中…' : '保存连接设置') }}</button></div>
                <p class="hint">{{ t(runtime.platform === 'linux' ? '填写 Linux 主机可访问的地址，保存后再测试连接。' : runtime.platform === 'docker' ? '填写容器内可访问的地址，保存后再测试连接。' : '填写 fnOS 主机可访问的地址，保存后再测试连接。') }}</p>
              </template>
              <template v-else>
                <div class="core-connection-summary"><div class="core-controller-summary"><span>Controller</span><strong class="mono">{{ manager.controller || '--' }}</strong><a class="core-port-settings-link" href="#settings?section=network" @click.prevent="openSettingsSection('network')">{{ t("端口设置") }}</a></div><div><span>Secret</span><div class="core-secret-display"><strong class="mono">{{ t(manager.hasSecret ? secretVisible ? revealedSecret : '********' : '未设置') }}</strong><button v-if="manager.hasSecret" class="core-secret-toggle" type="button" :disabled="secretLoading" :aria-label="t(secretVisible ? '隐藏 Secret' : '显示 Secret')" :aria-pressed="secretVisible" :title="t(secretVisible ? '隐藏 Secret' : '显示 Secret')" @click="toggleSecretVisibility"><svg viewBox="0 0 24 24" aria-hidden="true"><template v-if="secretVisible"><path d="M3 3l18 18" /><path d="M10.6 10.6a2 2 0 0 0 2.8 2.8" /><path d="M9.9 4.2A10.5 10.5 0 0 1 12 4c6.5 0 10 8 10 8a18 18 0 0 1-2.1 3.2" /><path d="M6.6 6.6C3.6 8.5 2 12 2 12s3.5 8 10 8a9.7 9.7 0 0 0 4.1-.9" /></template><template v-else><path d="M2 12s3.5-8 10-8 10 8 10 8-3.5 8-10 8S2 12 2 12Z" /><circle cx="12" cy="12" r="3" /></template></svg></button></div></div></div>
                <p v-if="system.coreMode === 'external'" class="hint">{{ t("自动读取外部 Core 配置；无法识别时，关闭自动检测并手动填写。") }}</p>
              </template>
            </div>
            </div>
            <div v-show="coreTab === 'delay'" id="core-panel-delay" role="tabpanel" aria-labelledby="core-tab-delay">
            <div class="settings-accordion-subsection core-healthcheck-section">
              <div v-if="behaviorMessage" class="core-healthcheck-save-state dns-autosave-state" :class="behaviorState" role="status" aria-live="polite">{{ t(behaviorMessage) }}</div>
              <div class="form-grid core-healthcheck-fields">
                <div class="field"><label for="core-healthcheck-preset">{{ t("测试地址") }}</label><AppSelect id="core-healthcheck-preset" :model-value="healthcheckPreset" @change="changeHealthcheckPreset" :options="[...(healthcheckPresets).map((preset) => ({ value: preset.id, label: (t(preset.label)) })), { value: 'custom', label: (t('自定义')) }]" /><span v-if="healthcheckPreset !== 'custom'" class="core-healthcheck-url mono">{{ t(manager.healthcheckUrl) }}</span></div>
                <div class="field"><label for="core-healthcheck-timeout">{{ t("超时") }}</label><div class="core-timeout-input"><input id="core-healthcheck-timeout" v-model.number="healthcheckTimeoutSeconds" type="number" min="1" max="30" step="1" @change="saveBehavior"><span>{{ t("秒") }}</span></div><span class="core-field-help">{{ t("范围 1～30 秒") }}</span></div>
              </div>
              <div v-if="healthcheckPreset === 'custom'" class="field core-custom-healthcheck"><label for="core-healthcheck-url">{{ t("自定义测试地址") }}</label><input id="core-healthcheck-url" v-model="manager.healthcheckUrl" @input="customHealthcheckMode = true" type="url" placeholder="https://example.com/generate_204" @change="saveBehavior"></div>
              <p class="core-healthcheck-note">{{ t("测试目标会影响延迟结果；测试超时不一定代表节点不可用。") }}</p>
            </div>
            </div>
            <div v-show="coreTab === 'geo'" id="core-panel-geo" role="tabpanel" aria-labelledby="core-tab-geo" class="geo-update-section">

              <div class="geo-update-body">
              <div class="geo-update-head">
                <div class="update-row-copy"><p>{{ t(geo.message || '由 Mihomo 管理地理数据库') }}</p><span v-if="geoMessage" class="geo-operation-state" :class="geoState" role="status" aria-live="polite"><span v-if="geoBusy" class="geo-spinner" /><span>{{ t(geoMessage) }}</span></span></div>
                <div class="geo-controls">
                  <label class="geo-auto"><input v-model="geoForm.autoUpdate" type="checkbox" :disabled="geo.readOnly || !geo.canUpdate || Boolean(geoBusy)"> {{ t("自动更新") }}</label>
                  <label class="geo-interval">{{ t("周期") }} <AppSelect :aria-label="t('周期')" v-model.number="geoForm.updateInterval" :disabled="geo.readOnly || !geo.canUpdate || Boolean(geoBusy)" :options="[{ value: 12, label: (t('12 小时')) }, { value: 24, label: (t('24 小时')) }, { value: 72, label: (t('3 天')) }, { value: 168, label: (t('7 天')) }]" /></label>
                  <button class="ghost" :disabled="geo.readOnly || !geo.canUpdate || Boolean(geoBusy)" @click="saveGeoSettings">{{ t(geoBusy === 'settings' ? '应用中…' : '保存设置') }}</button>
                  <button :disabled="!geo.canUpdate || Boolean(geoBusy)" @click="updateGeoData">{{ t(geoBusy === 'update' ? '更新中…' : '立即更新') }}</button>
                </div>
              </div>
              <div v-if="geo.error" class="local-warning">{{ t("读取 GEO 状态失败：") }}{{ t(geo.error) }}</div>
              <div class="geo-asset-grid">
                <div v-for="asset in geo.assets || []" :key="asset.key" class="geo-asset-row">
                  <div class="geo-asset-name"><strong>{{ t(asset.label || asset.key) }}</strong><span class="mono">{{ t(asset.fileName) }}</span></div>
                  <span class="geo-asset-size">{{ t(asset.present ? formatBytes(asset.size) : '未下载') }}</span>
                  <span class="geo-asset-time">{{ t(asset.present ? formatTime(asset.updatedAt) : '--') }}</span>
                  <span class="geo-asset-status" :class="asset.present ? 'ready' : 'missing'">{{ t(asset.present ? '可用' : '缺失') }}</span>
                  <div class="geo-asset-actions">
                    <button v-if="!asset.present" class="ghost geo-download-button" :disabled="geo.readOnly || !geo.canUpdate || Boolean(geoBusy)" @click="downloadGeoAsset(asset)">{{ t(geoBusy === `download-${asset.key}` ? '下载中…' : '下载') }}</button>
                    <a class="geo-asset-source" :href="asset.source" target="_blank" rel="noopener" :title="t(asset.source)">{{ t("来源") }}</a>
                  </div>
                </div>
              </div>
              </div>
            </div>
          </div>

          <div v-else-if="category.key === 'behavior'" class="settings-accordion-panel">
            <div class="log-display-settings"><div class="section-head"><h2>{{ t('日志显示') }}</h2></div>
              <div class="log-display-row"><label for="log-display-limit">{{ t('显示行数') }}</label><AppSelect id="log-display-limit" :disabled="logDisplayLoading || logDisplaySaving || !logDisplayReady" :model-value="logDisplayLimit" :options="logLineOptions.map(value => ({ value, label: value + ' ' + t('行') }))" @update:model-value="saveLogDisplayLimit" /></div>
              <p v-if="logDisplaySaving" class="hint" role="status">{{ t('保存中…') }}</p>
              <p v-if="logDisplayError" class="error" role="alert">{{ logDisplayError }}</p>
            </div>
<div v-if="runtime.capabilities.appIcons" class="app-icon-settings"><div class="section-head"><div><h2>{{ t("软件图标") }}</h2></div></div><div v-if="icons.error" class="local-warning">{{ t("读取图标设置失败：") }}{{ t(icons.error) }}</div><div class="app-icon-picker"><button v-for="icon in icons.options || []" :key="icon.id" type="button" class="app-icon-choice" :class="{ active: icon.id === selectedIcon }" :disabled="icons.ok === false || Boolean(busy)" :title="t(icon.name || icon.id)" @click="chooseIcon(icon.id)"><img :src="icon.preview || `${APP_PREFIX}/icons/${icon.id}_256.png`" alt=""><span class="app-icon-choice-state">{{ icon.id === selectedIcon ? '✓' : '' }}</span></button></div></div>
          </div>

          <div v-else-if="category.key === 'bypass'" class="settings-accordion-panel">
            <SettingToggle id="bypass-page-preference" :model-value="manager.bypassPageEnabled === true" :title="t('显示旁路由菜单')" :description="t('关闭后隐藏菜单并停止旁路由页面检查，不影响 TUN 或已有接管规则。')" :disabled="bypassPreferenceSaving" @update:model-value="manager.bypassPageEnabled = $event" @change="saveBypassPreference" />
            <p v-if="bypassPreferenceSaving" class="hint" role="status">{{ t('保存中…') }}</p>
          </div>
          <div v-else class="settings-accordion-panel update-panel">
 <div v-if="runtime.platform === 'linux'" class="section"><h2>{{ t("Linux 安装包更新") }}</h2><p>{{ t("当前版本 v") }}{{ t(runtime.version) }}{{ t("。使用 apt 安装新版 DEB，保留现有配置即可升级。") }}</p></div>
 <div v-if="runtime.platform === 'docker'" class="section"><h2>{{ t("Docker 镜像更新") }}</h2><p>{{ t("当前版本 v") }}{{ t(runtime.version) }}{{ t("。拉取新镜像并重新创建容器，保留数据卷即可升级。") }}</p></div>
            <div v-if="runtime.capabilities.appUpdates" class="update-row app-update-row">
              <div class="app-update-identity">
                <h2>Clash for fnOS</h2>
                <span class="update-meta">{{ t(platformLabel(appUpdate.platform)) }}</span>
              </div>
              <div class="app-update-version" :aria-label="t('Clash for fnOS 版本信息')" aria-live="polite">
                <template v-if="appUpdate.updateAvailable">
                  <span class="app-version-label">{{ t("当前") }}</span>
                  <strong class="app-current-version">v{{ t(String(appUpdate.currentVersion || '--').replace(/^v/, '')) }}</strong>
                  <span class="app-version-arrow" aria-hidden="true">→</span>
                  <span class="app-version-label">{{ t("最新") }}</span>
                  <strong class="app-update-latest-version">v{{ t(latestAppVersion) }}</strong>
                  <span class="app-update-badge">{{ t("新版本") }}</span>
                  <button type="button" class="changelog-link" @click="showChangelog(true)">{{ t("更新内容") }}</button>
                </template>
                <template v-else>
                  <span class="app-version-label">{{ t("当前版本") }}</span>
                  <strong class="app-current-version">v{{ t(String(appUpdate.currentVersion || '--').replace(/^v/, '')) }}</strong>
                  <span v-if="appUpdate.updateAvailable === false" class="app-update-current-status"><span aria-hidden="true">✓</span> {{ t("已是最新") }}</span>
                  <button type="button" class="changelog-link" @click="showChangelog()">{{ t("更新日志") }}</button>
                </template>
              </div>
              <div class="update-row-actions">
                <button v-if="appUpdate.updateAvailable && appInstallSupported !== false && !appInstall.outcomeUnknown" :disabled="appInstallActive || clearingAppInstall || busy === 'app-update' || appInstallSupported !== true" @click="installAppUpdate">{{ t(appInstallActive ? '更新中…' : appInstall.stage === 'error' && appInstall.targetVersion?.replace(/^v/, '') === latestAppVersion ? '重试更新' : '立即更新') }}</button>
                <button v-else-if="appUpdate.updateAvailable && appInstallSupported === false" @click="openAppUpdate">{{ t("下载更新") }}</button>
                <button class="ghost" :disabled="busy === 'app-update' || appInstallActive || clearingAppInstall" @click="checkAppUpdate">{{ t(busy === 'app-update' ? '检查中…' : '检查更新') }}</button>
                <a class="app-update-github" href="https://github.com/chenpingonline/Clash-for-fnos" target="_blank" rel="noopener noreferrer" :aria-label="t('打开 Clash for fnOS GitHub 仓库')" :title="t('GitHub 仓库')">
                  <svg viewBox="0 0 24 24" aria-hidden="true">
                    <path d="M12 .3a12 12 0 0 0-3.8 23.4c.6.1.8-.3.8-.6v-2.3c-3.3.7-4-1.4-4-1.4-.5-1.4-1.3-1.8-1.3-1.8-1.1-.7.1-.7.1-.7 1.2.1 1.8 1.2 1.8 1.2 1.1 1.8 2.8 1.3 3.5 1 .1-.8.4-1.3.8-1.6-2.7-.3-5.5-1.3-5.5-5.9 0-1.3.5-2.4 1.2-3.2-.1-.3-.5-1.5.1-3.2 0 0 1-.3 3.3 1.2a11.4 11.4 0 0 1 6 0C17 4.9 18 5.2 18 5.2c.7 1.7.3 2.9.1 3.2.8.8 1.2 1.9 1.2 3.2 0 4.6-2.8 5.6-5.5 5.9.4.4.8 1.1.8 2.2v3.3c0 .3.2.7.8.6A12 12 0 0 0 12 .3Z" />
                  </svg>
                </a>
              </div>
            </div>
            <div v-if="runtime.capabilities.appUpdates && appInstallProgressVisible" class="app-install-progress" role="status" aria-live="polite">
              <div class="app-install-progress-head"><strong>{{ t(appInstall.outcomeUnknown ? '上次升级结果未确认' : appInstallMessage) }}<template v-if="appInstall.stage === 'error' && appInstall.targetVersion"> · v{{ appInstall.targetVersion.replace(/^v/, '') }}</template></strong><span v-if="appInstallActive">{{ appInstall.progress }}%</span></div>
              <progress v-if="appInstallActive" :value="appInstall.progress" max="100" :aria-label="t('应用更新进度')" />
              <small v-if="appInstall.stage === 'downloading' && appInstall.total">{{ formatBytes(appInstall.downloaded || 0) }} / {{ formatBytes(appInstall.total) }}</small>
              <p v-if="appInstall.error" class="local-warning">{{ t(appInstall.error) }}</p>
              <small v-if="appInstallActive">{{ t('更新期间请勿关闭 NAS，完成后页面会自动重新加载。') }}</small>
              <div v-if="appInstall.stage === 'error'" class="install-recovery-actions">
                <button class="ghost" :disabled="clearingAppInstall || busy === 'app-update' || appInstallActive" @click="clearAppInstallFailure">{{ t('清除更新记录') }}</button>
                <button v-if="appUpdate.updateAvailable" class="changelog-link" @click="openAppUpdate">{{ t('下载 FPK 手动安装') }}</button>
              </div>
            </div>
            <p v-if="appInstallReason && runtime.capabilities.appUpdates" class="hint">{{ t(appInstallReason) }}</p>
            <div v-if="runtime.capabilities.appUpdates" class="app-update-preference">
              <span class="app-update-preference-copy"><strong>{{ t("更新提示") }}</strong><small>{{ t("启动时自动检查，有新版本时显示提示") }}</small></span>
              <label class="switch" :title="t('启用更新提示')"><input v-model="manager.notifyAppUpdates" :aria-label="t('启用更新提示')" type="checkbox" @change="saveAppUpdatePreference"><span /></label>
            </div>

            <p v-if="appUpdate.directRetry" class="hint">{{ t("常规请求失败，已通过不使用 HTTP/HTTPS 代理的重试获取更新信息。") }}</p>
          </div>
          </AsyncState>
          <button v-if="error && !loading" class="ghost" @click="load()">{{ t('重试') }}</button>
        </div>
        </template>
      </div>
    </div>
  <ChangelogModal :open="changelogOpen" :latest="changelogLatest ? appUpdate.latest : undefined" @close="changelogOpen = false" />
</template>

<style scoped>
.install-recovery-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; }
.log-display-settings { margin: 0 0 24px; }
.log-display-settings .section-head { margin-bottom: 10px; }
.log-display-row { display: flex; align-items: center; justify-content: space-between; gap: 20px; max-width: 360px; }
.log-display-row label { flex: none; white-space: nowrap; margin: 0; color: var(--text); font-size: 13px; }
.log-display-row :deep(.app-select) { flex: 0 0 140px; width: 140px; min-width: 0; height: 30px; min-height: 30px; padding: 4px 10px; font-size: 13px; }
.log-display-settings .hint { margin: 6px 0 0; font-size: 12px; line-height: 1.5; }


.settings-home :deep(.setting-search-highlight) { background-color: var(--accent-soft); box-shadow: inset 3px 0 var(--accent); border-radius: 6px; }
.settings-home :deep(.app-select:focus) { outline: none; border-color: var(--accent); }
.settings-compact #core-settings h2 { font-size: 16px; font-weight: 600; }
.settings-compact #core-settings .update-row-facts > strong { font-size: 13px; font-weight: 400; color: var(--muted); }
/* Flat category tabs and compact forms share the existing theme tokens. */
.settings-compact { max-width: none; }
.settings-category-tabs { display: flex; gap: 4px; overflow-x: auto; border-bottom: 1px solid var(--line); margin: 0; }
.settings-category-tabs > button { flex: none; display: inline-flex; align-items: center; gap: 8px; min-height: 38px; padding: 8px 12px; border: 0; border-bottom: 2px solid transparent; border-radius: 0; background: transparent; color: var(--muted); font-size: 13px; box-shadow: none; white-space: nowrap; }
.settings-category-tabs > button:hover { color: var(--text); background: var(--accent-soft); }
.settings-category-tabs > button[aria-selected="true"] { color: var(--accent-ink); border-bottom-color: var(--accent); }
.settings-category-tabs > button:focus-visible, .settings-category-panel:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.settings-category-panel { min-width: 0; }
.settings-compact .settings-accordion-panel { padding: 0; }
.settings-compact .settings-accordion-subsection { padding: 12px 0; }
.network-columns { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 20px; }
.network-columns > section { min-width: 0; }
.network-option-section { border-left: 1px solid var(--line); padding-left: 20px; }
.network-columns h2 { margin: 0; padding: 0 0 8px; border-bottom: 1px solid var(--line); font-size: 13px; font-weight: 650; }
.settings-compact .port-list, .settings-compact .network-options { display: flex; flex-direction: column; gap: 0; margin: 8px 0 0; border: 1px solid var(--line); border-radius: 9px; overflow: hidden; }
.settings-compact :deep(.port-row), .settings-compact :deep(.setting-toggle), .settings-compact .app-update-preference { min-width: 0; min-height: 58px; padding: 8px 12px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface-inset); box-shadow: none; }
.settings-compact :deep(.setting-toggle.disabled) { background: var(--surface-disabled); }
/* Group related rows instead of repeating a separate card around every option. */
.settings-compact .port-list :deep(.port-row),
.settings-compact .network-options :deep(.setting-toggle) { border: 0; border-bottom: 1px solid var(--line); border-radius: 0; }
.settings-compact .port-list :deep(.port-row:last-child),
.settings-compact .network-options :deep(.auth-setting) { border-bottom: 0; }
.settings-compact :deep(.port-input) { height: 32px; min-height: 32px; padding-block: 5px !important; }
.settings-compact :deep(.auth-setting > button) { min-height: 30px; padding: 5px 10px; font-size: 12px; }
/* The former accordion shell must not clip the inset DNS panel corners. */
.settings-compact .dns-settings-panel { overflow: visible; border-radius: 0; }
.settings-compact .dns-tab-panel { padding: 10px; border-radius: 9px; }
.settings-compact .section-head { margin-bottom: 10px; }
.settings-compact .tun-main-grid :deep(input),
.settings-compact .tun-main-grid :deep(.app-select),
.settings-compact .dns-field-grid input,
.settings-compact .dns-field-grid :deep(.app-select) { min-height: 32px; height: 32px; padding-block: 5px; }
.settings-compact .app-update-preference .switch { flex: none; }
.settings-compact .app-update-preference-copy small { white-space: normal; }
.settings-compact :deep(.port-row) { gap: 12px; }
.settings-compact :deep(.port-row-copy) { min-width: 0; }
.settings-compact :deep(.port-row-copy strong), .settings-compact :deep(.setting-toggle strong) { font-size: 13px; }
.settings-compact :deep(.port-row-copy span), .settings-compact :deep(.setting-toggle small), .settings-compact :deep(.setting-toggle > div > span), .settings-compact :deep(.lan-description) { font-size: 11px; line-height: 1.45; }
.settings-compact :deep(.port-row-control) { flex: none; gap: 10px; }
.settings-compact :deep(.port-input) { width: 82px !important; }
.settings-compact :deep(.auth-setting) { order: 4; }
.settings-compact :deep(.setting-toggle > div) { min-width: 0; }
.settings-compact :deep(.setting-toggle > .switch) { flex: none; }
.settings-compact .proxy-env-manage-grid,
.settings-compact .proxy-env-target-grid { gap: 8px; }

.settings-compact .port-dependency-note { margin: 0 0 12px; padding: 7px 10px; }
.settings-compact .dns-toggle-grid, .settings-compact .tun-option-grid { gap: 8px; }
.settings-compact .core-tabs, .settings-compact .dns-tabs { padding: 0 0 8px; }
@media (max-width: 1100px) {
  .network-columns { gap: 20px; }
  .network-option-section { padding-left: 20px; }
  .settings-category-tabs { gap: 0; }
  .settings-category-tabs > button { padding-inline: 10px; }
}
@media (max-width: 760px) {
  .network-columns { grid-template-columns: minmax(0, 1fr); gap: 24px; }
  .settings-compact :deep(.port-row) { grid-template-columns: minmax(0, 1fr) auto; }
  .settings-compact :deep(.port-input) { width: 72px !important; }
  .network-option-section { border-left: 0; padding-left: 0; }
  .settings-category-tabs > button { font-size: 13px; }
  .settings-compact .dns-toggle-grid, .settings-compact .tun-option-grid { grid-template-columns: minmax(0, 1fr); }
}

.core-update-status { padding: 14px 20px; border-top: 1px solid var(--line); }
.core-update-status-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; font-size: 12px; }
.core-update-status-head strong { font-weight: 550; overflow-wrap: anywhere; }
.core-update-status.error { color: var(--bad); }
.core-update-status.done { color: var(--good); }
.core-update-status progress { display: block; width: 100%; height: 8px; margin-top: 12px; accent-color: var(--accent); }
.core-download-facts { margin-top: 8px; color: var(--muted); font-size: 11px; }
.core-update-options { display: flex; align-items: center; flex-wrap: wrap; gap: 10px 16px; margin-top: 12px; }
.core-update-options button { margin-left: auto; height: 32px; min-height: 32px; padding: 0 11px; border-radius: 8px; background: var(--accent); font-size: 11px; line-height: 32px; white-space: nowrap; }

.changelog-link { padding: 2px 0; min-height: 0; background: transparent; border: 0; box-shadow: none; color: var(--accent); font-size: 12px; white-space: nowrap; }
.changelog-link:hover { text-decoration: underline; }
.core-mode-section .core-mode-controls button { height:32px; min-height:32px; padding:0 13px; border-radius:8px; font-size:11px; line-height:30px; }
.settings-compact .setting-toggle > .persist-selections-label { flex-direction:row;align-items:center;gap:6px; }
.core-detail-path { overflow-wrap:anywhere;white-space:normal; }
.connection-title { display:flex; align-items:center; gap:10px; flex-wrap:wrap; }

.core-tabs { display: flex; gap: 4px; padding: 8px 20px; }
.core-tabs button { border: 1px solid var(--line); background: transparent; color: var(--muted); box-shadow: none; border-radius: 7px; padding: 6px 12px; font-size: 12px; line-height: 18px; transition: border-color .16s ease, background .16s ease, color .16s ease; }
.core-tabs button:hover { border-color: color-mix(in srgb, var(--accent) 42%, var(--line)); background: color-mix(in srgb, var(--accent) 6%, transparent); color: var(--text); }
.core-tabs button[aria-selected="true"] { border-color: color-mix(in srgb, var(--accent) 48%, var(--line)); background: color-mix(in srgb, var(--accent) 14%, var(--panel2)); color: var(--accent); }
.core-tabs button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
#core-panel-connection > .core-connection-section { border-top: 0; }
#core-panel-geo { border-top: 0; }
#core-panel-geo .geo-update-summary { cursor: default; }
@media (max-width: 680px) { .core-tabs { padding: 8px 10px; } .core-tabs button { flex: 1; padding: 7px 6px; white-space: nowrap; } }

.core-connection-section .section-head { margin-bottom: 12px; }
.core-check { display: inline-flex; align-items: center; gap: 8px; font-size: 13px; line-height: 1.5; }
.core-check input { width: 16px; height: 16px; margin: 0; flex: none; accent-color: var(--accent); }
.core-connection-summary { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr); gap: 12px; margin-top: 10px; }
.core-connection-summary > div { min-height: 36px; display: flex; align-items: center; gap: 10px; min-width: 0; padding: 4px 10px; border: 1px solid var(--line); border-radius: 10px; background: var(--control-bg); }
.core-connection-summary span { font-size: 12px; color: var(--muted, #68748b); }
.core-connection-summary strong { min-width: 0; overflow: hidden; color: var(--text); font-size: 13px; text-overflow: ellipsis; white-space: nowrap; }
.core-controller-summary strong { flex: 1; }
.core-port-settings-link { flex: none; color: var(--accent); font-size: 11px; font-weight: 650; text-decoration: none; white-space: nowrap; }
.core-port-settings-link:hover { text-decoration: underline; }
#core-panel-delay > .core-healthcheck-section { border-top: 0; }
.core-healthcheck-save-state { margin: 0 0 10px; min-height: 0; text-align: right; }
.core-healthcheck-section .field label { font-size: 12px; font-weight: 600; color: var(--text); }
.core-healthcheck-section input, .core-healthcheck-section .app-select { min-height: 32px; height: 32px; padding: 4px 10px; font-size: 13px; }
.core-healthcheck-url, .core-field-help { font-size: 11px; line-height: 1.5; color: var(--muted); }
.core-healthcheck-url { overflow-wrap: anywhere; }
.core-timeout-input { height: 32px; display: flex; align-items: center; border: 1px solid var(--line); border-radius: 9px; background: var(--control-bg); overflow: hidden; }
.core-timeout-input:focus-within { border-color: var(--accent); box-shadow: none; }
.core-timeout-input input { height: 30px; min-height: 30px; min-width: 0; border: 0; border-radius: 0; background: transparent; box-shadow: none; }
.core-timeout-input span { flex: none; padding-right: 12px; color: var(--muted); font-size: 12px; }
.core-custom-healthcheck { max-width: 560px; margin-top: 12px; }
.core-healthcheck-note { margin: 16px 0 0; font-size: 11px; line-height: 1.6; color: var(--muted); }
.core-connection-footer { display: flex; align-items: center; justify-content: space-between; gap: 12px 24px; flex-wrap: wrap; margin-top: 12px; }
.core-startup-preference { margin-top: 14px; }
.core-startup-preference > .hint { margin: 5px 0 0; }
.core-startup-preference > .dns-autosave-state { margin-top: 4px; }
.core-healthcheck-fields { grid-template-columns: minmax(0, 372px) 150px; gap: 24px; align-items: start; }
.core-healthcheck-fields > .field { display: grid; grid-template-columns: 60px minmax(0, 1fr); align-items: center; gap: 6px 12px; }
.core-healthcheck-fields > .field:nth-child(2) { grid-template-columns: 28px minmax(0, 1fr); }
.core-healthcheck-fields > .field > label { white-space: nowrap; }
.core-healthcheck-fields > .field > span { grid-column: 2; }
.core-connection-section .hint, .core-mode-section .hint { margin: 10px 0 0; }
@media (max-width: 680px) {
  .core-connection-summary, .core-healthcheck-fields { grid-template-columns: minmax(0, 1fr); }
}

/* A label that wraps its control stays a .field column so spacing matches sibling fields. */
.field > label.field-control-label { display: flex; flex-direction: column; gap: inherit; }
/* Group Core status/actions separately from persistent startup choices. */
.settings-compact #core-settings #core-panel-manage { display: flex; flex-direction: column; gap: 8px; }
.settings-compact #core-settings .core-status-card,
.settings-compact #core-settings .core-mode-section { min-width: 0; margin: 0; padding: 10px 12px; border: 1px solid var(--line); border-radius: 9px; background: var(--surface-inset); }
.settings-compact #core-settings .core-update-row { display: grid; grid-template-columns: minmax(0, 1fr) auto; grid-template-areas: "copy actions" "facts actions"; gap: 4px 16px; min-height: 0; padding: 0; border: 0; }
.settings-compact #core-settings .core-update-row .update-row-copy { grid-area: copy; }
.settings-compact #core-settings .core-update-row .update-row-copy p { margin: 4px 0 0; }
.settings-compact #core-settings .core-update-row .update-row-facts { grid-area: facts; justify-content: flex-start; }
.settings-compact #core-settings .core-update-row .update-row-actions { grid-area: actions; margin-left: 0; align-self: center; }
.settings-compact #core-settings .core-mode-section .core-startup-preference { margin-top: 10px; padding-top: 8px; border-top: 1px solid var(--line); }
.settings-compact #core-settings .core-mode-section .core-startup-preference > .dns-autosave-state:empty { display: none; }
/* Match the network settings rows instead of repeating large nested cards. */
.settings-compact #core-panel-manage h2 { margin: 0; font-size: 13px; font-weight: 600; line-height: 1.5; }
.settings-compact #core-panel-manage .update-row-facts > strong { font-size: 12px; }
.settings-compact #core-panel-manage .update-meta { padding: 0; border: 0; border-radius: 0; background: transparent; font-size: 12px; line-height: 1.5; }
.settings-compact #core-panel-manage .core-mode-row { gap: 8px; }
.settings-compact #core-panel-manage .core-mode-row .section-head { margin: 0; }
.settings-compact #core-panel-manage .core-mode-section > .hint { margin: 6px 0 0; font-size: 12px; line-height: 1.5; }
.settings-compact #core-panel-manage .core-startup-preference .setting-toggle { min-height: 32px; padding: 0; border: 0; border-radius: 0; background: transparent; }
.settings-compact #core-panel-manage .core-startup-preference strong { font-size: 13px; font-weight: 600; }
.settings-compact #core-panel-manage .update-row-actions { flex-direction: row; flex-wrap: wrap; gap: 6px; }
.settings-compact #core-panel-manage .update-row-actions button,
.settings-compact #core-panel-manage .core-mode-controls button { height: 28px; min-height: 28px; padding: 4px 9px; font-size: 12px; line-height: 18px; }
.settings-compact #core-panel-manage .core-mode-controls :deep(.app-select) { height: 28px; min-height: 28px; padding: 4px 9px; font-size: 12px; }

@media (max-width: 720px) {
  .settings-compact #core-settings .core-update-row { grid-template-columns: minmax(0, 1fr); grid-template-areas: "copy" "facts" "actions"; gap: 8px; }
  .settings-compact #core-settings .core-update-row .update-row-actions { justify-content: flex-start; }
}

</style>
