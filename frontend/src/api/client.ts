export interface User {
  id: number
  username: string
  role: 'admin' | 'agent' | 'supplier'
  parent_id?: number
  ancestor_path: string
  invite_code: string
  status: string
  created_at: string
}

export interface Accounts {
  pending: number
  available: number
  withdrawing: number
}

export interface MyPriceRow {
  resource_type: string
  display_name: string
  category: 'api_key' | 'cloud_iam' | 'sub_account'
  pricing_mode: 'discount' | 'cny_per_usd'
  discount_pct: number
  exchange_rate: number
  platform_price: number
  my_buy_price: number
}

export interface Upstream {
  id: number
  name: string
  adapter_type: string
  sync_mode: string
  endpoint: string
  credit_limit: number
  unsettled_amount: number
  credit_score: number
  settlement_cycle_days: number
  status: string
  has_credential: boolean
}

export interface UpstreamQuote {
  id: number
  upstream_id: number
  upstream_name: string
  resource_type: string
  pricing_mode: 'discount' | 'cny_per_usd'
  discount_pct: number
  exchange_rate: number
  buy_price: number
  demand_quota: number
  filled_quota: number
  updated_at: string
}

export interface ProxyNode {
  id: number
  user_id: number
  protocol: string
  address: string
  region: string
  status: string
  bound_resource_id?: number
  last_checked_at?: string
  failure_count: number
  last_error: string
  created_at: string
}

export interface ResourceDispatchLog {
  id: number
  resource_id: number
  upstream_id: number
  upstream_name: string
  action: string
  matched_price: number
  router_score: number
  reason: string
  created_at: string
}

export interface UsageRecord {
  id: number
  resource_id: number
  user_id: number
  upstream_id: number
  prev_total_usd: number
  curr_total_usd: number
  delta_usd: number
  upstream_price: number
  gross_cny: number
  supplier_cny: number
  agent_commission: number
  platform_profit: number
  input_tokens: number
  output_tokens: number
  cache_tokens: number
  clawback_cny: number
  settlement_status: string
  created_at: string
}

export interface Resource {
  id: number
  user_id: number
  username: string
  resource_type: string
  category: string
  masked_credential: string
  declared_quota_usd: number
  tier: string
  tpm: number
  rpm: number
  concurrency: number
  account_mode: string
  proxy_type: string
  proxy_region: string
  proxy_url: string
  upstream_method: string
  remark: string
  status: string
  status_message: string
  current_upstream_id?: number
  upstream_name: string
  upstream_channel_id: string
  virtual_key: string
  sync_mode: string
  matched_up_price: number
  total_consumed_usd: number
  total_earned_cny: number
  upstream_reported_usd: number
  reconcile_base_usd: number
  reconcile_alert: boolean
  last_polled_at?: string
  created_at: string
}

export interface LedgerEntry {
  id: number
  user_id: number
  account_type: string
  direction: 'credit' | 'debit'
  amount: number
  balance_after: number
  biz_type: string
  ref_id: string
  remark: string
  created_at: string
}

export interface Withdrawal {
  id: number
  user_id: number
  username: string
  amount: number
  channel: string
  payout_address: string
  status: string
  tx_hash: string
  remark: string
  created_at: string
}

export const FX_RATE = 6.72

export const RES_TYPE_LABELS: Record<string, string> = {
  anthropic_key: 'Anthropic 官Key',
  openai_key: 'OpenAI 官Key',
  google_ai_key: 'Google AI Studio Key',
  openrouter_key: 'OpenRouter Key',
  vertex_adc: 'Google Vertex (ADC)',
  aws_bedrock: 'AWS Bedrock (ARN/AKSK)',
  azure_ai: 'Azure OpenAI / Claude',
  claude_console_sk: 'Claude Console SK 跑付号',
  google_ag_rt: 'Google AG 订阅号 (1// RT)',
  chatgpt_codex_rt: 'ChatGPT Plus/Codex 订阅号',
  kiro_account: 'Kiro (BuilderID / ksk_)',
}

export const CATEGORY_LABELS: Record<string, string> = {
  api_key: '官 Key',
  cloud_iam: '云厂商 IAM',
  sub_account: '订阅 / RT 跑付号',
}

export function formatMoney(cny: number, currency: 'CNY' | 'USD', digits = 2): string {
  if (currency === 'USD') {
    return `$${(cny / FX_RATE).toFixed(digits)}`
  }
  return `¥${cny.toFixed(digits)}`
}

export async function apiFetch<T = any>(path: string, options: RequestInit = {}): Promise<T> {
  const token = localStorage.getItem('relay_token')
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(options.headers as Record<string, string>),
  }
  if (token) {
    headers['Authorization'] = `Bearer ${token}`
  }
  const res = await fetch(path, { ...options, headers })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new Error(data.error || `请求失败 (${res.status})`)
  }
  return data as T
}
