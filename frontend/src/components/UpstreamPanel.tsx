import React, { useState } from 'react'
import { Server, Plus, Power, RefreshCw, Settings, PlugZap } from 'lucide-react'
import { apiFetch, Upstream } from '../api/client'

interface Props {
  upstreams: Upstream[]
  isAdmin: boolean
  onChanged: () => void
  onRefreshQuotes: () => void
  notify: (msg: string, isErr?: boolean) => void
}

const ADAPTER_LABELS: Record<string, string> = {
  lk999_openapi: 'LK999 官方 OpenAPI (/api/v1/openapi)',
  g1_supplier: 'G1 供应商 OpenAPI (/api/supplier, yfp_)',
  starcalc_004: '004号池 (slots + tree-settlements)',
  new_api: 'New-API / One-API 标准渠道协议',
  mock_http: '内置仿真 HTTP 上游',
  local_proxy: '阶段二自营号池网关 (直连大厂)',
}

export const UpstreamPanel: React.FC<Props> = ({
  upstreams,
  isAdmin,
  onChanged,
  onRefreshQuotes,
  notify,
}) => {
  const [name, setName] = useState('')
  const [adapterType, setAdapterType] = useState('lk999_openapi')
  const [syncMode, setSyncMode] = useState('push')
  const [endpoint, setEndpoint] = useState('')
  const [credential, setCredential] = useState('')
  const [creditLimit, setCreditLimit] = useState('50000')

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    try {
      await apiFetch('/api/upstreams', {
        method: 'POST',
        body: JSON.stringify({
          name,
          adapter_type: adapterType,
          sync_mode: syncMode,
          endpoint,
          credential,
          credit_limit: Number(creditLimit) || 50000,
        }),
      })
      setName('')
      setEndpoint('')
      setCredential('')
      notify('上游适配器已接入')
      onChanged()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  const toggle = async (id: number) => {
    try {
      await apiFetch(`/api/upstreams/${id}/toggle`, { method: 'POST' })
      notify('上游状态已切换')
      onChanged()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  const [editingId, setEditingId] = useState<number | null>(null)
  const [edit, setEdit] = useState({ endpoint: '', credential: '', sync_mode: 'push', credit_limit: '', settlement_cycle_days: '' })
  const [testingId, setTestingId] = useState<number | null>(null)

  const startEdit = (u: Upstream) => {
    setEditingId(u.id)
    setEdit({
      endpoint: u.endpoint,
      credential: '',
      sync_mode: u.sync_mode,
      credit_limit: String(u.credit_limit),
      settlement_cycle_days: String(u.settlement_cycle_days),
    })
  }

  const saveEdit = async (id: number) => {
    try {
      const body: any = {
        endpoint: edit.endpoint,
        sync_mode: edit.sync_mode,
        credit_limit: Number(edit.credit_limit) || undefined,
        settlement_cycle_days: edit.settlement_cycle_days === '' ? undefined : Number(edit.settlement_cycle_days),
      }
      if (edit.credential.trim()) body.credential = edit.credential.trim()
      await apiFetch(`/api/upstreams/${id}`, { method: 'PATCH', body: JSON.stringify(body) })
      notify('上游配置已保存（凭证已 AES-256-GCM 加密存储）')
      setEditingId(null)
      onChanged()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  const testConnection = async (id: number) => {
    setTestingId(id)
    try {
      const res = await apiFetch(`/api/upstreams/${id}/test`, { method: 'POST' })
      notify(res.message || '连通正常')
      onChanged()
    } catch (err: any) {
      notify(err.message, true)
    } finally {
      setTestingId(null)
    }
  }

  return (
    <div className="space-y-6">
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <div className="flex items-center justify-between mb-4">
          <div>
            <h3 className="text-base font-semibold text-white flex items-center gap-2">
              <Server className="w-4 h-4 text-cyan-400" />
              上游台子与适配器矩阵（已内置 LK999 / G1 / 004 / New-API / 自营号池）
            </h3>
            <p className="text-xs text-slate-400 mt-0.5">
              绿色 active 台子参与实时比价路由；standby 模板填入真实 API 密钥并启用即可直连外部生产台子
            </p>
          </div>
          <button
            onClick={onRefreshQuotes}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-cyan-300 border border-slate-700"
          >
            <RefreshCw className="w-3.5 h-3.5" /> 刷新报价
          </button>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
          {upstreams.map((u) => {
            const pct = u.credit_limit > 0 ? Math.min(100, (u.unsettled_amount / u.credit_limit) * 100) : 0
            return (
              <div key={u.id} className="bg-slate-950/70 border border-slate-800 rounded-xl p-4 space-y-3">
                <div className="flex items-start justify-between gap-2">
                  <div>
                    <div className="font-semibold text-white text-sm">{u.name}</div>
                    <div className="text-[11px] text-slate-500 font-mono mt-0.5 break-all">{u.endpoint}</div>
                  </div>
                  <span
                    className={`px-2 py-0.5 text-xs rounded-full shrink-0 ${
                      u.status === 'active'
                        ? 'bg-emerald-500/15 text-emerald-400'
                        : 'bg-slate-800 text-slate-400'
                    }`}
                  >
                    {u.status}
                  </span>
                </div>

                <div className="flex flex-wrap gap-1.5 text-[11px]">
                  <span className="px-2 py-0.5 rounded bg-slate-800 text-cyan-300">
                    {ADAPTER_LABELS[u.adapter_type] || u.adapter_type}
                  </span>
                  <span className="px-2 py-0.5 rounded bg-slate-800 text-amber-300">信用分 {u.credit_score}</span>
                  <span className="px-2 py-0.5 rounded bg-slate-800 text-slate-300">
                    {u.sync_mode === 'proxy' ? '轻反代' : '直推'} · T+{u.settlement_cycle_days}
                  </span>
                  <span
                    className={`px-2 py-0.5 rounded ${
                      u.has_credential ? 'bg-emerald-500/15 text-emerald-300' : 'bg-rose-500/15 text-rose-300'
                    }`}
                  >
                    {u.has_credential ? '已配置凭证' : '未配置凭证'}
                  </span>
                </div>

                <div>
                  <div className="flex justify-between text-xs text-slate-400 mb-1">
                    <span>未结敞口 / 信用上限</span>
                    <span>
                      ¥{u.unsettled_amount.toFixed(2)} / ¥{u.credit_limit.toFixed(0)}
                    </span>
                  </div>
                  <div className="w-full h-1.5 bg-slate-800 rounded-full overflow-hidden">
                    <div
                      className={`h-full ${pct > 80 ? 'bg-rose-500' : 'bg-cyan-500'}`}
                      style={{ width: `${pct}%` }}
                    />
                  </div>
                </div>

                {isAdmin && editingId === u.id && (
                  <div className="space-y-2 border-t border-slate-800 pt-3">
                    <input
                      value={edit.endpoint}
                      onChange={(e) => setEdit({ ...edit, endpoint: e.target.value })}
                      placeholder="Base URL"
                      className="w-full bg-slate-950 border border-slate-700 rounded px-2.5 py-1.5 text-xs text-white font-mono"
                    />
                    <input
                      type="password"
                      value={edit.credential}
                      onChange={(e) => setEdit({ ...edit, credential: e.target.value })}
                      placeholder={
                        u.adapter_type === 'starcalc_004'
                          ? '{"email":"...","password":"..."} 或登录 Token（留空不修改）'
                          : u.adapter_type === 'g1_supplier'
                          ? 'yfp_... 供应商 Open API Key（留空不修改）'
                          : 'Bearer Key / OpenAPI 密钥（留空不修改）'
                      }
                      className="w-full bg-slate-950 border border-slate-700 rounded px-2.5 py-1.5 text-xs text-white font-mono"
                    />
                    <div className="grid grid-cols-3 gap-2">
                      <select
                        value={edit.sync_mode}
                        onChange={(e) => setEdit({ ...edit, sync_mode: e.target.value })}
                        className="bg-slate-950 border border-slate-700 rounded px-2 py-1.5 text-xs text-white"
                      >
                        <option value="push">直推</option>
                        <option value="proxy">轻反代</option>
                      </select>
                      <input
                        type="number"
                        value={edit.credit_limit}
                        onChange={(e) => setEdit({ ...edit, credit_limit: e.target.value })}
                        placeholder="信用上限¥"
                        className="bg-slate-950 border border-slate-700 rounded px-2 py-1.5 text-xs text-white"
                      />
                      <input
                        type="number"
                        value={edit.settlement_cycle_days}
                        onChange={(e) => setEdit({ ...edit, settlement_cycle_days: e.target.value })}
                        placeholder="T+N 天"
                        className="bg-slate-950 border border-slate-700 rounded px-2 py-1.5 text-xs text-white"
                      />
                    </div>
                    <div className="flex gap-2">
                      <button
                        onClick={() => saveEdit(u.id)}
                        className="flex-1 py-1.5 rounded bg-emerald-600 hover:bg-emerald-500 text-xs text-white"
                      >
                        保存配置
                      </button>
                      <button
                        onClick={() => setEditingId(null)}
                        className="flex-1 py-1.5 rounded bg-slate-800 hover:bg-slate-700 text-xs text-slate-300"
                      >
                        取消
                      </button>
                    </div>
                  </div>
                )}

                {isAdmin && (
                  <div className="grid grid-cols-3 gap-2">
                    <button
                      onClick={() => (editingId === u.id ? setEditingId(null) : startEdit(u))}
                      className="inline-flex items-center justify-center gap-1 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-slate-200"
                    >
                      <Settings className="w-3.5 h-3.5" /> 配置
                    </button>
                    <button
                      onClick={() => testConnection(u.id)}
                      disabled={testingId === u.id}
                      className="inline-flex items-center justify-center gap-1 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-cyan-300 disabled:opacity-50"
                    >
                      <PlugZap className="w-3.5 h-3.5" /> {testingId === u.id ? '测试中' : '测连通'}
                    </button>
                    <button
                      onClick={() => toggle(u.id)}
                      className="inline-flex items-center justify-center gap-1 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-slate-200"
                    >
                      <Power className="w-3.5 h-3.5" />
                      {u.status === 'active' ? '暂停' : '启用'}
                    </button>
                  </div>
                )}
              </div>
            )
          })}
        </div>
      </div>

      {isAdmin && (
        <form onSubmit={handleCreate} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
          <h3 className="text-base font-semibold text-white flex items-center gap-2">
            <Plus className="w-4 h-4 text-emerald-400" />
            接入新上游台子
          </h3>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <input
              required
              placeholder="上游名称 (如: LK999 生产账号)"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
            />
            <select
              value={adapterType}
              onChange={(e) => setAdapterType(e.target.value)}
              className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
            >
              {Object.entries(ADAPTER_LABELS).map(([k, v]) => (
                <option key={k} value={k}>
                  {v}
                </option>
              ))}
            </select>
            <select
              value={syncMode}
              onChange={(e) => setSyncMode(e.target.value)}
              className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
            >
              <option value="push">直推凭证 (OpenAPI / Supplier API)</option>
              <option value="proxy">轻反代虚拟 Key (官Key防黑账)</option>
            </select>
            <input
              required
              placeholder="Base URL (如 https://token.lk999.ai)"
              value={endpoint}
              onChange={(e) => setEndpoint(e.target.value)}
              className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
            />
            <input
              placeholder="Bearer Key (如 yfp_... 或 OpenAPI 密钥，AES加密存储)"
              value={credential}
              onChange={(e) => setCredential(e.target.value)}
              className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
            />
            <input
              type="number"
              placeholder="最大未结信用敞口 (CNY)"
              value={creditLimit}
              onChange={(e) => setCreditLimit(e.target.value)}
              className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
            />
          </div>
          <button
            type="submit"
            className="px-4 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-sm font-medium text-white"
          >
            保存并接入
          </button>
        </form>
      )}
    </div>
  )
}
