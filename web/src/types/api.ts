export type CoreMode = 'auto' | 'external' | 'managed'
export type RuntimeMode = 'rule' | 'global' | 'direct'

export interface ApiErrorPayload {
  error?: string
  message?: string
}

export interface CoreBootstrap {
  state?: string
  mode?: string | null
  coreMode?: CoreMode
  delivery?: 'online' | 'bundled' | 'external'
  message?: string
  error?: string
  progress?: number
}

export interface CoreAvailabilityItem {
  installed?: boolean
  running?: boolean
  binaryPath?: string | null
  configPath?: string | null
}

export interface SystemStatus {
  available?: boolean
  privileged?: boolean
  mode?: 'external' | 'managed'
  coreMode?: CoreMode
  currentVersion?: string
  controllerVersion?: { version?: string }
  binaryPath?: string
  configPath?: string
  managedMixedPort?: number
  canRestartService?: boolean
  bootstrap?: CoreBootstrap
  coreAvailability?: {
    external?: CoreAvailabilityItem
    managed?: CoreAvailabilityItem
  }
  error?: string
}

export interface RuntimeConfig {
  mode?: RuntimeMode
  'mixed-port'?: number
  port?: number
  'socks-port'?: number
  'redir-port'?: number
  'tproxy-port'?: number
  'allow-lan'?: boolean
  ipv6?: boolean
  tun?: { enable?: boolean }
}

export interface StatusResponse {
  online?: boolean
  version?: { version?: string }
  configs?: RuntimeConfig
  connections?: {
    count?: number
    uploadTotal?: number
    downloadTotal?: number
    memory?: number
  }
}

export interface CoreHealth extends StatusResponse {
  online: boolean
  system?: SystemStatus
  bootstrap?: CoreBootstrap
  error?: string
}

export interface ProxyEnvironmentManagement {
  active?: boolean
  suspendedReason?: string | null
  mixedPort?: number
  settings?: {
    enabled?: boolean
    followMixedPort?: boolean
    port?: number
    noProxy?: string
    targets?: { environment?: boolean; profile?: boolean; bashrc?: boolean }
  }
}

export interface ProxyVariable {
  key?: string
  value?: string
  line?: number
}

export interface ProxyEnvironmentFile {
  path?: string
  exists?: boolean
  readable?: boolean
  variables?: ProxyVariable[]
  error?: string
}

export interface ProxyEnvironmentResponse {
  ok?: boolean
  error?: string
  files?: ProxyEnvironmentFile[]
  managerEnvironment?: ProxyVariable[]
  helperEnvironment?: ProxyVariable[]
  mihomoEnvironment?: { pid?: number | null; variables?: ProxyVariable[] }
  management?: ProxyEnvironmentManagement | null
  operation?: { changed?: string[] }
}

export interface ProxyNode {
  type?: string
  now?: string
  all?: string[]
  testUrl?: string
  history?: Array<{ delay?: number }>
}

export interface GroupDelayTarget {
  mode: 'auto' | 'global' | 'custom'
  url: string
  configUrl?: string
  expected?: string
  source: 'global' | 'config' | 'custom'
}
export interface GroupDelayContext {
  scope: string
  globalUrl: string
  groups: Record<string, GroupDelayTarget>
}

export interface ProxiesResponse {
  delayContext?: GroupDelayContext
  proxies?: Record<string, ProxyNode>
  groupOrder?: string[]
  groupOrderSource?: 'startup' | 'managed' | string
}

export interface ProxyProvider {
  type?: string
  vehicleType?: string
  updatedAt?: string
  proxies?: ProxyNode[]
}

export interface ProxyProvidersResponse { providers?: Record<string, ProxyProvider> }

export interface DelayResponse { delay?: number }

export interface TrafficSample {
  time: number
  up: number
  down: number
}

export interface TrafficHistoryResponse {
  samples?: TrafficSample[]
}

export interface ProfilesResponse { defaultUserAgent?: string; items?: ProfileItem[] }
export type ProfileExtensionKind = 'rules' | 'proxies' | 'groups' | 'override' | 'script'

export interface ExitLocationResponse {
  ip?: string
  country?: string
  countryCode?: string
  region?: string
  city?: string
  timezone?: string
  utcOffset?: string
  via?: 'mixed' | 'http' | 'socks5' | 'direct' | string
  updatedAt?: number
}

export interface ProfileJob {
  jobId?: string
  profileId?: string
  operation?: 'update' | 'update-activate' | 'activate'
  state?: 'pending' | 'running' | 'done' | 'failed'
  stage?: string
  message?: string
  error?: string
  result?: { target?: string; unchanged?: boolean; durationMs?: number; stages?: Record<string, number>; lastDownload?: ProfileItem['lastDownload'] }
}

export interface ProfileItem {
  customUserAgent?: string
  id: string
  name: string
  type: 'remote' | 'local' | string
  current?: boolean
  url?: string
  sourcePath?: string
  updatedAt?: number
  lastError?: string
  intervalMinutes?: number
  autoUpdate?: boolean
  autoApply?: boolean
  subscriptionInfo?: unknown
  lastDownload?: DownloadInfo
}

export interface ProfileFieldDiff {
  field: string
  added: string[]
  removed: string[]
  modified: string[]
  addedCount: number
  removedCount: number
  modifiedCount: number
  orderChanged: boolean
}

export interface ProfilePreviewStep {
  kind: ProfileExtensionKind
  scope: 'global' | 'profile'
  source: string
  line?: number
  error?: string
  changes?: ProfileFieldDiff[]
  logs?: { level: string; message: string; line?: number }[]
}

export interface ProfilePreview {
  id?: string
  name: string
  activePath?: string
  activeName?: string
  candidate?: string
  changes?: ProfileFieldDiff[]
  steps?: ProfilePreviewStep[]
  validation?: { ok: boolean; durationMs: number }
  problem?: string
  problemStage?: string
}

export interface DownloadInfo {
  method?: string
  status?: number
  label?: string
  durationMs?: number
  unchanged?: boolean
  conditional?: boolean
  attempts?: Array<{ label?: string; skipped?: boolean; status?: number; error?: string }>
}

export interface LocalProcess {
  pid?: number
  exe?: string
  args?: string[]
  containerized?: boolean
}

export interface LocalRuntime {
  mode?: 'managed' | 'external' | 'auto' | string
  running?: boolean
  pid?: number
  binaryPath?: string
  configPath?: string
  binaryVersion?: string
  message?: string
}

export interface LocalConfigCandidate {
  token?: string
  path?: string
  source?: string
  namespace?: string
  readable?: boolean
  permissionDenied?: boolean
  exists?: boolean
  size?: number
  mtime?: number
}

export interface LocalDiscoveryResponse {
  error?: string
  authorizedPaths?: string[]
  runtime?: LocalRuntime
  processes?: LocalProcess[]
  candidates?: LocalConfigCandidate[]
}

export interface ConnectionItem {
  id: string
  rule?: string
  rulePayload?: string
  chains?: string[]
  upload?: number
  download?: number
  metadata?: {
    host?: string
    destinationIP?: string
    destinationPort?: string | number
    sourceIP?: string
    sourcePort?: string | number
    network?: string
    process?: string
  }
}

export interface ConnectionsResponse {
  connections?: ConnectionItem[]
  uploadTotal?: number
  downloadTotal?: number
}

export interface RuleProvider {
  behavior?: string
  vehicleType?: string
  type?: string
  ruleCount?: number
  updatedAt?: string
}

export interface RuleItem {
  type?: string
  index?: number
  payload?: string
  proxy?: string
  size?: number
  extra?: { disabled?: boolean }
}

export interface RulesResponse {
  scope?: string
  rules?: RuleItem[]
}

export interface LogItem {
  time?: string | number
  level?: string
  type?: string
  message?: string
  payload?: string
}

export interface AppIconOption {
  id: string
  name?: string
  description?: string
  preview?: string
}

export interface AppIconsResponse {
  ok?: boolean
  selected?: string
  defaultId?: string
  requiresWindowReload?: boolean
  error?: string
  options?: AppIconOption[]
}

export interface PortSetting { enabled?: boolean; port?: number }
export interface ProxyAccount { username: string; password: string }
export interface ProxyAuthentication { accounts: ProxyAccount[]; skipAuthPrefixes: string[] }
export interface TunSetting {
  enabled?: boolean
  stack?: '' | 'mixed' | 'system' | 'gvisor' | 'mips'
  congestionController?: '' | 'cubic' | 'reno' | 'bbr' | 'bbr3'
  mtu?: number
  routeExcludeAddress?: string[]
  autoRoute?: boolean
  autoRedirect?: boolean
  autoDetectInterface?: boolean
  dnsHijack?: boolean
  strictRoute?: boolean
}
export interface DnsMapping { matcher: string; servers: string[] }
export interface HostMapping { host: string; values: string[] }
export interface DnsSetting {
  enable?: boolean; listen?: string; enhancedMode?: string; fakeIpRange?: string; fakeIpRange6?: string
  fakeIpFilterMode?: string; ipv6?: boolean; preferH3?: boolean; respectRules?: boolean; useHosts?: boolean
  useSystemHosts?: boolean; directNameserverFollowPolicy?: boolean; defaultNameserver?: string[]; nameserver?: string[]
  fallback?: string[]; proxyServerNameserver?: string[]; directNameserver?: string[]; fakeIpFilter?: string[]
  nameserverPolicy?: DnsMapping[]; fallbackGeoip?: boolean; fallbackGeoipCode?: string; fallbackIpCidr?: string[]
  fallbackDomain?: string[]; hosts?: HostMapping[]
}
export interface IndependentListener {
  id: string; name: string; type: 'mixed' | 'socks' | 'http'; listen: string; port: number; proxy: string; enabled: boolean; udp?: boolean; users: ProxyAccount[]
}
export interface IndependentListenerStatus { enabled?: boolean; current?: boolean; profileId?: string; unassigned?: IndependentListener[]; reservedPorts?: number[]; entries: IndependentListener[]; targets: string[]; targetGroups?: string[]; missingTargets: string[] }
export interface NetworkSetting {
  independentListenersEnabled?: boolean
  independentListenerScope?: string
  independentListeners?: IndependentListenerStatus
  controller?: { host?: string; port?: number }
  mixed?: PortSetting; socks?: PortSetting; http?: PortSetting; redir?: PortSetting; tproxy?: PortSetting
  allowLan?: boolean; bindAddress?: string; dnsEnabled?: boolean; dnsOverrideEnabled?: boolean; dns?: DnsSetting
  proxyAuthentication?: ProxyAuthentication
  core?: { ipv6?: boolean; unifiedDelay?: boolean }; tun?: TunSetting
}
export interface TunFeatures { coreVersion?: string; defaultStack?: '' | 'gvisor' | 'mips'; mips?: boolean; congestionController?: boolean }
export interface NetworkSettingsResponse {
  tunFeatures?: TunFeatures
  offline?: boolean
  error?: string
  controller?: string
  settings?: NetworkSetting | null
  tunCapability?: { supported?: boolean; tunDevice?: boolean; permission?: boolean; reason?: string; message?: string }
  activation?: string
  activationReason?: string
  proxyEnvironment?: ProxyEnvironmentResponse
}
export interface ManagerSettings {
  bypassPageEnabled?: boolean
  controllerAutoDetect?: boolean
  controller?: string
  hasSecret?: boolean
  healthcheckUrl?: string
  healthcheckTimeout?: number
  persistSelections?: boolean
  notifyAppUpdates: boolean
}
export interface AppUpdateInfo {
  directRetry?: boolean
  appName?: string; currentVersion?: string; platform?: string; sourceConfigured?: boolean; releaseRepo?: string; updateAvailable?: boolean; error?: string
  latest?: { tag?: string; name?: string; body?: string; publishedAt?: string; htmlUrl?: string; asset?: { name?: string; url?: string; size?: number } | null }
}

export interface AppInstallStatus {
  outcomeUnknown?: boolean
  stage: 'idle' | 'queued' | 'downloading' | 'verifying' | 'installing' | 'restarting' | 'success' | 'error'
  targetVersion?: string
  progress: number
  downloaded?: number
  total?: number
  error?: string
  updatedAt?: number
}
export interface AppInstallResponse {
  csrfToken?: string
  supported: boolean
  reason?: string
  status: AppInstallStatus
}

export interface GeoAsset {
  key: 'geoip' | 'geosite' | 'mmdb' | 'asn' | string
  label?: string
  fileName?: string
  present?: boolean
  size?: number
  updatedAt?: number
  source?: string
  status?: 'ready' | 'missing' | string
}

export interface GeoStatus {
  ok?: boolean
  mode?: 'managed' | 'external' | string
  readOnly?: boolean
  canUpdate?: boolean
  message?: string
  configPath?: string
  homeDir?: string
  settings?: { autoUpdate?: boolean; updateInterval?: number }
  assets?: GeoAsset[]
  error?: string
}

export interface TunDiagnostics {
  capability: NonNullable<NetworkSettingsResponse['tunCapability']>
  probe: { device: boolean; driver: boolean; usable: boolean; error?: string }
  platform: string; os: string; arch: string; kernel: string
  repairable: boolean; ok?: boolean; error?: string; steps?: string[]
}

export interface TunState {
  phase: 'checking' | 'switching' | 'enabled' | 'disabled' | 'stopped' | 'unknown' | 'mismatch'
  message: string
  desiredEnabled?: boolean
  runtimeEnabled?: boolean
  interface?: { name: string; checked: boolean; exists: boolean; up: boolean; tun: boolean; reason?: string }
  capability?: NonNullable<NetworkSettingsResponse['tunCapability']>
  operation?: { active: boolean; enabled: boolean; stage: string; message: string }
  requirements?: { dnsEnabled: boolean; hijackEnabled: boolean; fakeIP: boolean; issues: string[]; warnings: string[] }
}
