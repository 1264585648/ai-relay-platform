import React, { useEffect, useState } from 'react'
import { Users, Copy, Check, Save } from 'lucide-react'
import { apiFetch, User } from '../api/client'

interface Props {
  user: User
  notify: (msg: string, isErr?: boolean) => void
}

export const AgentPanel: React.FC<Props> = ({ user, notify }) => {
  const [data, setData] = useState<any>(null)
  const [edits, setEdits] = useState<Record<string, string>>({})
  const [copied, setCopied] = useState(false)

  const load = async () => {
    try {
      const res = await apiFetch('/api/agent/team')
      setData(res)
      const map: Record<string, string> = {}
      for (const r of res.pricing_rows || []) {
        map[r.resource_type] = String(r.sub_price)
      }
      setEdits(map)
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  useEffect(() => {
    load()
  }, [])

  const copyCode = () => {
    navigator.clipboard.writeText(user.invite_code)
    setCopied(true)
    setTimeout(() => setCopied(false), 1500)
  }

  const savePrice = async (resourceType: string) => {
    try {
      await apiFetch('/api/agent/pricing', {
        method: 'POST',
        body: JSON.stringify({
          resource_type: resourceType,
          sub_price: Number(edits[resourceType]),
        }),
      })
      notify('下级级差单价已更新，后续跑量将自动按新价差拆账')
      load()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  return (
    <div className="space-y-6">
      {/* Invite Card */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 flex flex-wrap items-center justify-between gap-4">
        <div>
          <h3 className="text-base font-semibold text-white flex items-center gap-2">
            <Users className="w-4 h-4 text-indigo-400" />
            发展代理与团队推广
          </h3>
          <p className="text-xs text-slate-400 mt-1">
            下级注册时填写你的邀请码，系统将自动写入代理关系树（ancestor_path），下级每笔跑量自动给你结算级差佣金。
          </p>
        </div>
        <div className="flex items-center gap-2 bg-slate-950 border border-slate-700 rounded-lg px-4 py-2">
          <span className="text-xs text-slate-400">我的邀请码:</span>
          <span className="text-lg font-mono font-bold text-indigo-400">{user.invite_code}</span>
          <button onClick={copyCode} className="ml-2 text-slate-400 hover:text-white">
            {copied ? <Check className="w-4 h-4 text-emerald-400" /> : <Copy className="w-4 h-4" />}
          </button>
        </div>
      </div>

      {/* Spread Pricing Config (for Agent / Admin) */}
      {(user.role === 'agent' || user.role === 'admin') && (
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <h3 className="text-base font-semibold text-white mb-1">代理级差定价配置（防穿仓模型）</h3>
          <p className="text-xs text-slate-400 mb-4">
            你给下级设定的单价不能高于你自己的拿货单价，差额即为你的每美元跑量佣金。
          </p>
          <div className="overflow-x-auto">
            <table className="w-full text-sm text-left">
              <thead className="text-xs text-slate-400 border-b border-slate-800">
                <tr>
                  <th className="py-2 pr-4">资源类型</th>
                  <th className="py-2 pr-4">我的拿货单价</th>
                  <th className="py-2 pr-4">给下级的结算单价 (元/$1)</th>
                  <th className="py-2 pr-4">我的每刀级差佣金</th>
                  <th className="py-2 text-right">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/70">
                {(data?.pricing_rows || []).map((row: any) => (
                  <tr key={row.resource_type}>
                    <td className="py-2.5 pr-4 font-medium text-slate-200">{row.display_name}</td>
                    <td className="py-2.5 pr-4 text-cyan-400 font-mono">¥{Number(row.my_buy_price).toFixed(3)}</td>
                    <td className="py-2.5 pr-4">
                      <input
                        type="number"
                        step="0.01"
                        value={edits[row.resource_type] ?? ''}
                        onChange={(e) => setEdits({ ...edits, [row.resource_type]: e.target.value })}
                        className="w-28 bg-slate-950 border border-slate-700 rounded px-2.5 py-1 text-sm text-white font-mono"
                      />
                    </td>
                    <td className="py-2.5 pr-4 text-emerald-400 font-mono">
                      ¥{Math.max(0, Number(row.my_buy_price) - Number(edits[row.resource_type] || 0)).toFixed(3)}
                    </td>
                    <td className="py-2.5 text-right">
                      <button
                        onClick={() => savePrice(row.resource_type)}
                        className="inline-flex items-center gap-1 px-3 py-1 rounded bg-indigo-600 hover:bg-indigo-500 text-xs text-white"
                      >
                        <Save className="w-3.5 h-3.5" /> 保存
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Subordinates Table */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <h3 className="text-base font-semibold text-white mb-4">
          我的下级团队 ({(data?.subordinates || []).length})
        </h3>
        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left">
            <thead className="text-xs text-slate-400 border-b border-slate-800">
              <tr>
                <th className="py-2 pr-4">用户ID</th>
                <th className="py-2 pr-4">用户名</th>
                <th className="py-2 pr-4">角色</th>
                <th className="py-2 pr-4">邀请码</th>
                <th className="py-2">注册时间</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70">
              {(data?.subordinates || []).map((u: User) => (
                <tr key={u.id}>
                  <td className="py-2.5 pr-4 text-slate-400">#{u.id}</td>
                  <td className="py-2.5 pr-4 font-medium text-white">{u.username}</td>
                  <td className="py-2.5 pr-4 text-xs uppercase text-cyan-300">{u.role}</td>
                  <td className="py-2.5 pr-4 font-mono text-slate-300">{u.invite_code}</td>
                  <td className="py-2.5 text-xs text-slate-500">{new Date(u.created_at).toLocaleString()}</td>
                </tr>
              ))}
              {(data?.subordinates || []).length === 0 && (
                <tr>
                  <td colSpan={5} className="py-6 text-center text-slate-500">
                    暂无下级成员，可退出后用你的邀请码注册一个新账号测试级差分润
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  )
}
