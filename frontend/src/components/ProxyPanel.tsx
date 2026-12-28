import React, { useEffect, useState } from 'react'
import { Globe, Plus, Trash2, HeartPulse } from 'lucide-react'
import { apiFetch, ProxyNode } from '../api/client'

interface Props {
  isAdmin: boolean
  notify: (msg: string, isErr?: boolean) => void
}

export const ProxyPanel: React.FC<Props> = ({ isAdmin, notify }) => {
  const [proxies, setProxies] = useState<ProxyNode[]>([])
  const [text, setText] = useState('')
  const [proto, setProto] = useState('socks5')
  const [region, setRegion] = useState('US')
  const [checking, setChecking] = useState(false)

  const load = async () => {
    try {
      const res = await apiFetch('/api/proxies')
      setProxies(res.proxies || [])
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  useEffect(() => {
    load()
  }, [])

  const handleImport = async (e: React.FormEvent) => {
    e.preventDefault()
    try {
      const res = await apiFetch('/api/proxies/batch', {
        method: 'POST',
        body: JSON.stringify({ proxies_text: text, default_protocol: proto, region }),
      })
      setText('')
      notify(`成功导入 ${res.added} 条代理节点`)
      load()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  const handleCheckAll = async () => {
    setChecking(true)
    try {
      const res = await apiFetch('/api/proxies/check', { method: 'POST' })
      notify(`探活完成：检测 ${res.checked} 个，异常 ${res.unhealthy} 个，自动迁移绑定资源 ${res.migrated} 个`)
      load()
    } catch (err: any) {
      notify(err.message, true)
    } finally {
      setChecking(false)
    }
  }

  const handleDelete = async (id: number) => {
    try {
      await apiFetch(`/api/proxies/${id}`, { method: 'DELETE' })
      notify('代理已删除')
      load()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  return (
    <div className="space-y-6">
      <form onSubmit={handleImport} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
        <div>
          <h3 className="text-base font-semibold text-white flex items-center gap-2">
            <Globe className="w-4 h-4 text-cyan-400" />
            {isAdmin ? '代理 IP 池管理（对齐 G1 独占代理 & 004 HTTP 代理规范）' : '我的代理 IP'}
          </h3>
          <p className="text-xs text-slate-400 mt-0.5">
            支持批量导入 <code>socks5://user:pass@host:port</code> 或 <code>http://host:port</code>；支持连续失败自动标记异常并迁移已绑定资源到同协议同地区健康代理
          </p>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          <select
            value={proto}
            onChange={(e) => setProto(e.target.value)}
            className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
          >
            <option value="socks5">默认协议: SOCKS5</option>
            <option value="http">默认协议: HTTP/HTTPS（Claude SK 推荐）</option>
          </select>
          <select
            value={region}
            onChange={(e) => setRegion(e.target.value)}
            className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
          >
            <option value="US">地区: 美国 US</option>
            <option value="JP">地区: 日本 JP</option>
            <option value="SG">地区: 新加坡 SG</option>
          </select>
        </div>

        <textarea
          rows={3}
          required
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="每行一个代理地址，如：&#10;http://user:pass@1.2.3.4:8080&#10;socks5://user:pass@5.6.7.8:1080"
          className="w-full bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white font-mono"
        />
        <button
          type="submit"
          className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-cyan-600 hover:bg-cyan-500 text-xs font-medium text-white"
        >
          <Plus className="w-4 h-4" /> 批量导入代理池
        </button>
      </form>

      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <div className="flex flex-wrap items-center justify-between gap-3 mb-4">
          <h3 className="text-base font-semibold text-white">当前代理节点 ({proxies.length})</h3>
          {isAdmin && (
            <button
              onClick={handleCheckAll}
              disabled={checking}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-emerald-600/20 hover:bg-emerald-600/30 text-emerald-300 border border-emerald-500/30 text-xs font-medium disabled:opacity-50"
            >
              <HeartPulse className={`w-3.5 h-3.5 ${checking ? 'animate-pulse' : ''}`} />
              {checking ? '探活检测中...' : '立即全量探活与异常迁移'}
            </button>
          )}
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left">
            <thead className="text-xs text-slate-400 border-b border-slate-800">
              <tr>
                <th className="py-2 pr-4">ID</th>
                <th className="py-2 pr-4">协议</th>
                <th className="py-2 pr-4">代理地址</th>
                <th className="py-2 pr-4">地区</th>
                <th className="py-2 pr-4">健康状态 / 失败计数</th>
                <th className="py-2 pr-4">最近检测</th>
                <th className="py-2 text-right">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70">
              {proxies.map((p) => (
                <tr key={p.id}>
                  <td className="py-2.5 pr-4 text-slate-400">#{p.id}</td>
                  <td className="py-2.5 pr-4 uppercase text-xs font-mono text-cyan-300">{p.protocol}</td>
                  <td className="py-2.5 pr-4 font-mono text-xs text-slate-200">{p.address}</td>
                  <td className="py-2.5 pr-4 text-xs text-slate-300">{p.region}</td>
                  <td className="py-2.5 pr-4 text-xs">
                    <span
                      className={`px-2 py-0.5 rounded-full ${
                        p.status === 'unhealthy'
                          ? 'bg-rose-500/15 text-rose-400'
                          : p.status === 'bound'
                          ? 'bg-amber-500/15 text-amber-300'
                          : 'bg-emerald-500/15 text-emerald-400'
                      }`}
                    >
                      {p.status === 'unhealthy'
                        ? `异常 (${p.failure_count}次)`
                        : p.status === 'bound'
                        ? `已绑定 #${p.bound_resource_id}`
                        : '空闲健康'}
                    </span>
                    {p.last_error && (
                      <div className="text-[11px] text-rose-400/80 mt-0.5 max-w-[220px] truncate" title={p.last_error}>
                        {p.last_error}
                      </div>
                    )}
                  </td>
                  <td className="py-2.5 pr-4 text-xs text-slate-500">
                    {p.last_checked_at ? new Date(p.last_checked_at).toLocaleTimeString() : '未检测'}
                  </td>
                  <td className="py-2.5 text-right">
                    {p.status !== 'bound' && (
                      <button
                        onClick={() => handleDelete(p.id)}
                        className="p-1.5 rounded hover:bg-rose-500/20 text-slate-400 hover:text-rose-400"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  )
}
