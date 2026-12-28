import React, { useEffect, useState } from 'react'
import { PlusCircle, Send, Archive, Activity, ShieldCheck, Layers, Upload, Copy, Check, History } from 'lucide-react'
import { apiFetch, formatMoney, RES_TYPE_LABELS, Resource, ResourceDispatchLog } from '../api/client'

interface Props {
  resources: Resource[]
  currency: 'CNY' | 'USD'
  isAdmin: boolean
  presetType?: { type: string; nonce: number } | null
  onChanged: () => void
  onPollUsage: () => void
  notify: (msg: string, isErr?: boolean) => void
}

const STATUS_LABEL: Record<string, string> = {
  running: '运行中',
  idle_pool: '待分配',
  cooldown: '冷却中',
  exhausted: '已耗尽',
  retired: '已下架',
  banned: '封禁/失效',
  invalid: '凭证无效',
}

const STATUS_BADGE: Record<string, string> = {
  running: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30',
  idle_pool: 'bg-cyan-500/15 text-cyan-300 border-cyan-500/30',
  cooldown: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
  exhausted: 'bg-slate-700/50 text-slate-300 border-slate-600',
  retired: 'bg-indigo-500/15 text-indigo-300 border-indigo-500/30',
  banned: 'bg-rose-500/15 text-rose-400 border-rose-500/30',
}

const CATEGORY_TYPES: Record<string, string[]> = {
  api_key: ['anthropic_key', 'openai_key', 'google_ai_key', 'openrouter_key'],
  cloud_iam: ['vertex_adc', 'aws_bedrock', 'azure_ai'],
  sub_account: ['claude_console_sk', 'google_ag_rt', 'chatgpt_codex_rt', 'kiro_account'],
}

export const ResourcePanel: React.FC<Props> = ({ resources, currency, isAdmin, presetType, onChanged, onPollUsage, notify }) => {
  const [catTab, setCatTab] = useState<'api_key' | 'cloud_iam' | 'sub_account'>('api_key')
  const [resourceType, setResourceType] = useState('anthropic_key')
  const [credentialsText, setCredentialsText] = useState('')
  const [credentialFileName, setCredentialFileName] = useState('')
  const [quota, setQuota] = useState('150')
  const [tpm, setTpm] = useState('100000')
  const [rpm, setRpm] = useState('60')
  const [concurrency, setConcurrency] = useState('8')
  const [accountMode, setAccountMode] = useState('normal')
  const [proxyType, setProxyType] = useState('bind_multi')
  const [proxyRegion, setProxyRegion] = useState('US')
  const [proxyURL, setProxyURL] = useState('')
  const [upstreamMethod, setUpstreamMethod] = useState('direct')
  const [remark, setRemark] = useState('')
  const [autoDispatch, setAutoDispatch] = useState(true)
  const [statusFilter, setStatusFilter] = useState<'all' | 'running' | 'retired'>('all')
  const [submitting, setSubmitting] = useState(false)
  const [copiedId, setCopiedId] = useState<number | null>(null)
  const [dispatchLogs, setDispatchLogs] = useState<ResourceDispatchLog[]>([])

  const loadLogs = async () => {
    if (!isAdmin) return // dispatch logs contain upstream identities and prices
    try {
      const res = await apiFetch('/api/resources/dispatch-logs')
      setDispatchLogs(res.logs || [])
    } catch {
      // ignore
    }
  }

  useEffect(() => {
    loadLogs()
  }, [resources.length])

  // Preselect the resource type chosen from the overview market (去上号).
  useEffect(() => {
    if (!presetType) return
    const cat = (Object.keys(CATEGORY_TYPES) as ('api_key' | 'cloud_iam' | 'sub_account')[]).find((c) =>
      CATEGORY_TYPES[c].includes(presetType.type),
    )
    if (cat) {
      setCatTab(cat)
      setResourceType(presetType.type)
      setCredentialsText('')
      setCredentialFileName('')
      document.getElementById('resource-submit-form')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
    }
  }, [presetType?.nonce])

  const switchCategory = (c: 'api_key' | 'cloud_iam' | 'sub_account') => {
    setCatTab(c)
    setResourceType(CATEGORY_TYPES[c][0])
    setCredentialsText('')
    setCredentialFileName('')
  }

  const handleFileUpload = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    setCredentialFileName(file.name)
    const reader = new FileReader()
    reader.onload = () => {
      const content = String(reader.result || '').trim()
      if (content) {
        // Compress multi-line JSON to a single line for batch submission
        try {
          const parsed = JSON.parse(content)
          setCredentialsText(JSON.stringify(parsed))
        } catch {
          setCredentialsText(content)
        }
        notify(`已加载凭证文件: ${file.name}`)
      }
    }
    reader.readAsText(file)
  }

  const fillDemoBatch = () => {
    const r = () => Math.random().toString(36).slice(2, 12) + Math.random().toString(36).slice(2, 8)
    setCredentialFileName('')
    if (resourceType === 'anthropic_key') {
      setCredentialsText(`sk-ant-api03-demo${r()}\nsk-ant-api03-demo${r()}`)
    } else if (resourceType === 'openai_key') {
      setCredentialsText(`sk-proj-demo${r()}\nsk-proj-demo${r()}`)
    } else if (resourceType === 'google_ai_key') {
      setCredentialsText(`AIzaSyDemo${r()}`)
    } else if (resourceType === 'openrouter_key') {
      setCredentialsText(`sk-or-v1-demo${r()}`)
    } else if (resourceType === 'claude_console_sk') {
      setCredentialsText(`user1@mail.com----sk-ant-sid01-demo${r()}\nuser2@mail.com----sk-ant-sid01-demo${r()}`)
    } else if (resourceType === 'google_ag_rt') {
      setCredentialsText(`ag1@gmail.com----pass----1//0gDemo${r()}`)
    } else if (resourceType === 'chatgpt_codex_rt') {
      setCredentialsText(`rt_demo_codex_${r()}`)
    } else if (resourceType === 'kiro_account') {
      setCredentialsText(`ksk_demo_${r()}|us-east-1`)
    } else if (resourceType === 'aws_bedrock') {
      setCredentialsText(`{"arn":"arn:aws:iam::123456789012:role/BedrockRelay","aws_region":"us-east-1","aws_project_id":"demo"}`)
    } else if (resourceType === 'azure_ai') {
      setCredentialsText(`{"api_key":"azure-demo-key-${r()}","adc_config":{"url":"https://demo.services.ai.azure.com"}}`)
    } else {
      setCredentialsText(`{"project_id":"demo-${r().slice(0, 6)}","region":"us-central1","client_email":"sa@demo.iam.gserviceaccount.com"}`)
    }
  }

  const handleBatchSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setSubmitting(true)
    try {
      const res = await apiFetch('/api/resources/batch', {
        method: 'POST',
        body: JSON.stringify({
          resource_type: resourceType,
          credentials_text: credentialsText,
          credential_file_name: credentialFileName,
          declared_quota_usd: Number(quota) || 150,
          tpm: Number(tpm) || 100000,
          rpm: Number(rpm) || 60,
          concurrency: Number(concurrency) || 8,
          account_mode: accountMode,
          proxy_type: proxyType,
          proxy_region: proxyRegion,
          proxy_url: proxyURL,
          upstream_method: upstreamMethod,
          remark,
          auto_dispatch: autoDispatch,
        }),
      })
      setCredentialsText('')
      setCredentialFileName('')
      if (res.fail_count > 0) {
        notify(`批量上号完成：成功 ${res.success_count} 条，失败 ${res.fail_count} 条（${res.items.find((i: any) => !i.ok)?.error}）`, res.success_count === 0)
      } else {
        notify(`批量上号成功！共提交 ${res.success_count} 条${isAdmin ? '，已完成查重加密与自动比价同步' : '，已完成校验并开始分配'}`)
      }
      onChanged()
      loadLogs()
    } catch (err: any) {
      notify(err.message, true)
    } finally {
      setSubmitting(false)
    }
  }

  const handleDispatch = async (id: number) => {
    try {
      await apiFetch(`/api/resources/${id}/dispatch`, { method: 'POST' })
      notify(isAdmin ? '已重新比价并同步至最优上游' : '已重新分配')
      onChanged()
      loadLogs()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  const handleRetire = async (id: number) => {
    try {
      await apiFetch(`/api/resources/${id}/recall`, { method: 'POST' })
      notify('已转空位退役并释放独占代理（历史产值永久保留计入结算）')
      onChanged()
      loadLogs()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  const copyVirtualKey = (id: number, vkey: string) => {
    navigator.clipboard.writeText(vkey)
    setCopiedId(id)
    notify('已复制轻反代虚拟 Key（可直接请求 /v1/chat/completions 或 /v1/messages）')
    setTimeout(() => setCopiedId(null), 1500)
  }

  const filtered = resources.filter((r) => {
    if (statusFilter === 'running') return r.status === 'running'
    if (statusFilter === 'retired') return r.status === 'retired'
    return true
  })

  return (
    <div className="space-y-6">
      {/* Multi-category Batch Submit Form */}
      <form id="resource-submit-form" onSubmit={handleBatchSubmit} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-base font-semibold text-white flex items-center gap-2">
              <PlusCircle className="w-4 h-4 text-cyan-400" />
              {isAdmin ? '全品类批量供货上号（对齐 LK999 / G1 / 004 行业标准）' : '批量上号'}
            </h3>
            <p className="text-xs text-slate-400 mt-0.5">
              {isAdmin
                ? '支持多行批量或导入 .json/.txt 凭证文件；自动执行 HMAC-SHA256 防重、AES-GCM 加密、轻反代虚拟 Key 隔离与跨台子比价分发'
                : '一行一条或导入 .json/.txt 文件；凭证加密存储、自动查重，校验通过后自动分配跑量'}
            </p>
          </div>
          <div className="flex items-center gap-2">
            <label className="inline-flex items-center gap-1.5 text-xs px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-indigo-300 border border-slate-700 cursor-pointer">
              <Upload className="w-3.5 h-3.5" />
              {credentialFileName ? `文件: ${credentialFileName}` : '导入 JSON/TXT 文件'}
              <input type="file" accept=".json,.txt" onChange={handleFileUpload} className="hidden" />
            </label>
            <button
              type="button"
              onClick={fillDemoBatch}
              className="text-xs px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-cyan-300 border border-slate-700"
            >
              一键生成测试凭证
            </button>
          </div>
        </div>

        {/* Category Tabs */}
        <div className="flex flex-wrap gap-2 border-b border-slate-800 pb-3">
          {[
            { id: 'api_key', label: '官 Key (OpenAI / Anthropic / Google / OpenRouter)' },
            { id: 'cloud_iam', label: '云厂商 IAM (Vertex ADC / AWS Bedrock / Azure)' },
            { id: 'sub_account', label: '订阅 / RT 跑付号 (Claude SK / AG RT / Codex / Kiro)' },
          ].map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => switchCategory(t.id as any)}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium ${
                catTab === t.id
                  ? 'bg-cyan-500/20 text-cyan-300 border border-cyan-500/40'
                  : 'bg-slate-950 text-slate-400 border border-slate-800 hover:text-white'
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>

        <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
          <div>
            <label className="block text-xs text-slate-400 mb-1">具体资源类型</label>
            <select
              value={resourceType}
              onChange={(e) => setResourceType(e.target.value)}
              className="w-full bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
            >
              {CATEGORY_TYPES[catTab].map((k) => (
                <option key={k} value={k}>
                  {RES_TYPE_LABELS[k]}
                </option>
              ))}
            </select>
          </div>

          <div>
            <label className="block text-xs text-slate-400 mb-1">代理绑定模式</label>
            <select
              value={proxyType}
              onChange={(e) => setProxyType(e.target.value)}
              className="w-full bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
            >
              <option value="bind_multi">平台代理池 (多IP轮换)</option>
              <option value="bind_single">独占单 IP (从代理池自动绑定)</option>
              <option value="bind_custom">自定义代理地址</option>
            </select>
          </div>

          <div>
            <label className="block text-xs text-slate-400 mb-1">代理地区 / 账号模式</label>
            <div className="flex gap-2">
              <select
                value={proxyRegion}
                onChange={(e) => setProxyRegion(e.target.value)}
                className="w-1/2 bg-slate-950 border border-slate-700 rounded-lg px-2 py-2 text-sm text-white"
              >
                <option value="US">美国 US</option>
                <option value="JP">日本 JP</option>
                <option value="SG">新加坡 SG</option>
              </select>
              <select
                value={accountMode}
                onChange={(e) => setAccountMode(e.target.value)}
                className="w-1/2 bg-slate-950 border border-slate-700 rounded-lg px-2 py-2 text-sm text-white"
              >
                <option value="normal">普通号</option>
                <option value="fast">速刷号</option>
              </select>
            </div>
          </div>

          <div>
            <label className="block text-xs text-slate-400 mb-1">
              {catTab === 'sub_account' ? '并发数 / 接入模式' : 'TPM / RPM 限速'}
            </label>
            {catTab === 'sub_account' ? (
              <div className="flex gap-2">
                <input
                  type="number"
                  value={concurrency}
                  onChange={(e) => setConcurrency(e.target.value)}
                  placeholder="并发"
                  className="w-1/2 bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-2 text-sm text-white"
                />
                <select
                  value={upstreamMethod}
                  onChange={(e) => setUpstreamMethod(e.target.value)}
                  className="w-1/2 bg-slate-950 border border-slate-700 rounded-lg px-2 py-2 text-sm text-white"
                >
                  <option value="direct">直连 direct</option>
                  <option value="cli">CLI 模式</option>
                  <option value="cli2">CLI2 模式</option>
                </select>
              </div>
            ) : (
              <div className="flex gap-2">
                <input
                  type="number"
                  value={tpm}
                  onChange={(e) => setTpm(e.target.value)}
                  placeholder="TPM"
                  className="w-1/2 bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-2 text-sm text-white"
                />
                <input
                  type="number"
                  value={rpm}
                  onChange={(e) => setRpm(e.target.value)}
                  placeholder="RPM"
                  className="w-1/2 bg-slate-950 border border-slate-700 rounded-lg px-2.5 py-2 text-sm text-white"
                />
              </div>
            )}
          </div>
        </div>

        {proxyType === 'bind_custom' && (
          <div>
            <label className="block text-xs text-slate-400 mb-1">
              {isAdmin
                ? '自定义代理地址（注：004 号池仅支持 http/https，G1 支持 socks5/http）'
                : '自定义代理地址（Claude SK 建议使用 http/https 代理）'}
            </label>
            <input
              type="text"
              value={proxyURL}
              onChange={(e) => setProxyURL(e.target.value)}
              placeholder="http://user:pass@host:port 或 socks5://user:pass@host:port"
              className="w-full bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white font-mono"
            />
          </div>
        )}

        <div>
          <label className="block text-xs text-slate-400 mb-1">
            批量凭证输入（一行一个，支持 Key / 邮箱----sk-ant-... / 1//0g... RT / ADC JSON）
          </label>
          <textarea
            rows={3}
            required
            value={credentialsText}
            onChange={(e) => setCredentialsText(e.target.value)}
            placeholder="每行粘贴一条凭证，支持一次性批量提交..."
            className="w-full bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white font-mono"
          />
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-3 items-center">
          <input
            type="number"
            value={quota}
            onChange={(e) => setQuota(e.target.value)}
            placeholder="单号预估额度 (USD)"
            className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-1.5 text-xs text-white"
          />
          <input
            type="text"
            value={remark}
            onChange={(e) => setRemark(e.target.value)}
            placeholder="批次备注 (可选)"
            className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-1.5 text-xs text-white"
          />
          <div className="flex items-center justify-end gap-4">
            <label className="inline-flex items-center gap-1.5 text-xs text-slate-300 cursor-pointer">
              <input
                type="checkbox"
                checked={autoDispatch}
                onChange={(e) => setAutoDispatch(e.target.checked)}
                className="rounded border-slate-600 bg-slate-950"
              />
              {isAdmin ? '自动比价推上游' : '校验后自动分配'}
            </label>
            <button
              type="submit"
              disabled={submitting}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-cyan-600 hover:bg-cyan-500 text-xs font-medium text-white disabled:opacity-50"
            >
              <ShieldCheck className="w-4 h-4" />
              {submitting ? '批量验活中...' : '批量提交上号'}
            </button>
          </div>
        </div>
      </form>

      {/* Resource Pool List */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <div className="flex flex-wrap items-center justify-between gap-3 mb-4">
          <div className="flex items-center gap-2">
            <Layers className="w-4 h-4 text-cyan-400" />
            <h3 className="text-base font-semibold text-white">资源号池 ({filtered.length})</h3>
            <div className="ml-3 flex gap-1 bg-slate-950 p-0.5 rounded-lg border border-slate-800 text-xs">
              {[
                { id: 'all', label: '全部' },
                { id: 'running', label: '在线跑量' },
                { id: 'retired', label: '已退役 (保留产值)' },
              ].map((f) => (
                <button
                  key={f.id}
                  onClick={() => setStatusFilter(f.id as any)}
                  className={`px-2.5 py-1 rounded ${
                    statusFilter === f.id ? 'bg-slate-800 text-white' : 'text-slate-400'
                  }`}
                >
                  {f.label}
                </button>
              ))}
            </div>
          </div>
          {isAdmin && (
            <button
              onClick={onPollUsage}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-emerald-600/20 hover:bg-emerald-600/30 text-emerald-300 border border-emerald-500/30 text-xs font-medium"
            >
              <Activity className="w-3.5 h-3.5" />
              手动拉取上游账单
            </button>
          )}
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left">
            <thead className="text-xs text-slate-400 border-b border-slate-800">
              <tr>
                <th className="py-2.5 pr-3">ID / 归属</th>
                <th className="py-2.5 pr-3">{isAdmin ? '类型 / 凭证(脱敏) / 虚拟Key' : '类型 / 凭证(脱敏)'}</th>
                {isAdmin && <th className="py-2.5 pr-3">当前上游 / 模式</th>}
                <th className="py-2.5 pr-3">消耗(USD)</th>
                <th className="py-2.5 pr-3">累计收益({currency})</th>
                <th className="py-2.5 pr-3">状态</th>
                <th className="py-2.5 text-right">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70">
              {filtered.map((r) => (
                <tr key={r.id} className="hover:bg-slate-800/30">
                  <td className="py-3 pr-3">
                    <div className="font-medium text-white">#{r.id}</div>
                    <div className="text-xs text-slate-500">{r.username}</div>
                  </td>
                  <td className="py-3 pr-3">
                    <div className="text-slate-200">{RES_TYPE_LABELS[r.resource_type] || r.resource_type}</div>
                    <div className="text-xs font-mono text-slate-400">{r.masked_credential}</div>
                    {r.virtual_key && (
                      <div className="flex items-center gap-1 text-[11px] font-mono text-cyan-400 mt-0.5">
                        <span>反代Key: {r.virtual_key.slice(0, 18)}...</span>
                        <button
                          type="button"
                          onClick={() => copyVirtualKey(r.id, r.virtual_key)}
                          className="text-slate-400 hover:text-white"
                          title="复制完整虚拟 Key"
                        >
                          {copiedId === r.id ? <Check className="w-3 h-3 text-emerald-400" /> : <Copy className="w-3 h-3" />}
                        </button>
                      </div>
                    )}
                    <div className="text-[11px] text-slate-500 mt-0.5">
                      代理: {r.proxy_type} ({r.proxy_region})
                      {r.proxy_url ? ` · ${r.proxy_url}` : ''}
                    </div>
                  </td>
                  {isAdmin && (
                    <td className="py-3 pr-3">
                      <div className="text-slate-200">{r.upstream_name || '待分配'}</div>
                      <div className="text-xs text-slate-500">
                        {r.sync_mode ? (r.sync_mode === 'proxy' ? '轻反代虚拟Key' : '直推上游') : '-'}
                        {r.matched_up_price > 0 ? ` · ${formatMoney(r.matched_up_price, currency, 3)}/$1` : ''}
                      </div>
                    </td>
                  )}
                  <td className="py-3 pr-3 font-mono text-emerald-400">
                    ${r.total_consumed_usd.toFixed(2)}
                    {r.sync_mode === 'proxy' && r.virtual_key && (
                      <div
                        className={`text-[11px] mt-0.5 ${r.reconcile_alert ? 'text-rose-400' : 'text-slate-500'}`}
                        title="本地网关计量为准；上游上报低于本地超过阈值即判定为少报/吃量"
                      >
                        上游上报 ${r.upstream_reported_usd.toFixed(2)}
                        {r.reconcile_alert && <span className="ml-1 px-1 rounded bg-rose-500/20">少报告警</span>}
                      </div>
                    )}
                  </td>
                  <td className="py-3 pr-3 font-semibold text-amber-300 font-mono">
                    {formatMoney(r.total_earned_cny, currency)}
                  </td>
                  <td className="py-3 pr-3">
                    <span
                      className={`inline-block px-2 py-0.5 text-xs rounded-full border ${
                        STATUS_BADGE[r.status] || 'bg-slate-800 text-slate-300 border-slate-700'
                      }`}
                    >
                      {STATUS_LABEL[r.status] || r.status}
                    </span>
                    <div className="text-[11px] text-slate-500 mt-0.5 max-w-[200px] truncate" title={r.status_message}>
                      {r.status_message}
                    </div>
                  </td>
                  <td className="py-3 text-right space-x-1.5">
                    {r.status === 'idle_pool' && (
                      <button
                        onClick={() => handleDispatch(r.id)}
                        className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-cyan-600/20 hover:bg-cyan-600/30 text-cyan-300 text-xs"
                      >
                        <Send className="w-3 h-3" /> 分发
                      </button>
                    )}
                    {r.status === 'running' && (
                      <button
                        onClick={() => handleRetire(r.id)}
                        className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-indigo-600/20 hover:bg-indigo-600/30 text-indigo-300 text-xs"
                      >
                        <Archive className="w-3 h-3" /> 转空位退役
                      </button>
                    )}
                  </td>
                </tr>
              ))}
              {filtered.length === 0 && (
                <tr>
                  <td colSpan={isAdmin ? 7 : 6} className="py-8 text-center text-slate-500">
                    暂无该状态资源，可在上方「一键生成测试凭证」→「批量提交上号」
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Dispatch Audit Logs (admin only) */}
      {isAdmin && (
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <div className="flex items-center justify-between mb-3">
          <h3 className="text-base font-semibold text-white flex items-center gap-2">
            <History className="w-4 h-4 text-indigo-400" />
            路由调度与切流审计日志 ({dispatchLogs.length})
          </h3>
          <span className="text-xs text-slate-500">轻反代网关端点：POST /v1/chat/completions · POST /v1/messages</span>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-xs text-left">
            <thead className="text-slate-400 border-b border-slate-800">
              <tr>
                <th className="py-2 pr-3">时间</th>
                <th className="py-2 pr-3">资源</th>
                <th className="py-2 pr-3">动作</th>
                <th className="py-2 pr-3">目标上游</th>
                <th className="py-2 pr-3">路由评分 / 报价</th>
                <th className="py-2">决策原因</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/60">
              {dispatchLogs.map((l) => (
                <tr key={l.id}>
                  <td className="py-2 pr-3 text-slate-500">{new Date(l.created_at).toLocaleTimeString()}</td>
                  <td className="py-2 pr-3 font-mono text-slate-200">#{l.resource_id}</td>
                  <td className="py-2 pr-3">
                    <span className="px-2 py-0.5 rounded bg-slate-800 text-cyan-300 font-mono">{l.action}</span>
                  </td>
                  <td className="py-2 pr-3 text-slate-300">{l.upstream_name}</td>
                  <td className="py-2 pr-3 font-mono text-emerald-400">
                    {l.router_score ? `${l.router_score.toFixed(3)} · ¥${l.matched_price.toFixed(3)}` : '-'}
                  </td>
                  <td className="py-2 text-slate-400">{l.reason}</td>
                </tr>
              ))}
              {dispatchLogs.length === 0 && (
                <tr>
                  <td colSpan={6} className="py-4 text-center text-slate-500">
                    暂无调度记录
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
      )}
    </div>
  )
}
