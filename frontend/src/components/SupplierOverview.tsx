import React, { useEffect, useMemo, useState } from 'react'
import {
  Wallet,
  TrendingUp,
  TrendingDown,
  Layers,
  Clock,
  Flame,
  ArrowRight,
  CheckCircle2,
  Circle,
  AlertTriangle,
  RefreshCw,
  Activity,
} from 'lucide-react'
import { apiFetch, CATEGORY_LABELS, formatMoney, RES_TYPE_LABELS } from '../api/client'

type Heat = 'hot' | 'normal' | 'nearly_full' | 'paused'

interface MarketRow {
  resource_type: string
  display_name: string
  category: 'api_key' | 'cloud_iam' | 'sub_account'
  my_price: number
  heat: Heat
}

interface OverviewData {
  onboarding: { has_resource: boolean; has_earning: boolean; has_withdrawal: boolean }
  kpi: {
    today_earned_cny: number
    yesterday_earned_cny: number
    running: number
    total: number
    attention: number
    pending_cny: number
    available_cny: number
    withdrawing_cny: number
    next_unlock_at: string | null
  }
  market: MarketRow[]
  pool: Record<string, number>
  attention: { id: number; resource_type: string; masked_credential: string; status: string; hint: string }[]
  trend: { date: string; earned_cny: number; consumed_usd: number }[]
  recent: { time: string; kind: string; text: string; amount: number }[]
}

interface Props {
  currency: 'CNY' | 'USD'
  onGoSubmit: (resourceType?: string) => void
  onGoFinance: () => void
  notify: (msg: string, isErr?: boolean) => void
}

const HEAT_META: Record<Heat, { label: string; cls: string }> = {
  hot: { label: '急收', cls: 'bg-rose-500/15 text-rose-300 border-rose-500/30' },
  normal: { label: '正常收货', cls: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30' },
  nearly_full: { label: '即将饱和', cls: 'bg-amber-500/15 text-amber-300 border-amber-500/30' },
  paused: { label: '暂停收货', cls: 'bg-slate-800 text-slate-500 border-slate-700' },
}

const POOL_META: { key: string; label: string; color: string }[] = [
  { key: 'running', label: '运行中', color: 'bg-emerald-500' },
  { key: 'cooldown', label: '冷却中', color: 'bg-amber-400' },
  { key: 'idle_pool', label: '待分配', color: 'bg-cyan-500' },
  { key: 'exhausted', label: '已耗尽', color: 'bg-slate-500' },
  { key: 'banned', label: '封禁/失效', color: 'bg-rose-500' },
  { key: 'retired', label: '已下架', color: 'bg-indigo-400' },
]

const STATUS_LABEL: Record<string, string> = {
  banned: '已封禁',
  invalid: '凭证无效',
  idle_pool: '待分配',
  cooldown: '冷却中',
}

const KIND_META: Record<string, { label: string; cls: string }> = {
  earn: { label: '跑量入账', cls: 'text-emerald-400' },
  spread: { label: '级差佣金', cls: 'text-indigo-300' },
  unlock: { label: '解冻', cls: 'text-cyan-300' },
  withdraw: { label: '提现', cls: 'text-amber-300' },
  refund: { label: '退回', cls: 'text-cyan-300' },
  clawback: { label: '冲正', cls: 'text-rose-400' },
}

function relTime(iso: string): string {
  const t = new Date(iso)
  const now = new Date()
  const sameDay = t.toDateString() === now.toDateString()
  const y = new Date(now)
  y.setDate(now.getDate() - 1)
  const hm = t.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
  if (sameDay) return hm
  if (t.toDateString() === y.toDateString()) return `昨天 ${hm}`
  return `${t.getMonth() + 1}/${t.getDate()} ${hm}`
}

export const SupplierOverview: React.FC<Props> = ({ currency, onGoSubmit, onGoFinance, notify }) => {
  const [data, setData] = useState<OverviewData | null>(null)
  const [cat, setCat] = useState<'all' | 'api_key' | 'cloud_iam' | 'sub_account'>('all')
  const [loading, setLoading] = useState(false)

  const load = async () => {
    setLoading(true)
    try {
      setData(await apiFetch('/api/supplier/overview'))
    } catch (err: any) {
      notify(err.message, true)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    load()
    const timer = setInterval(load, 30000)
    return () => clearInterval(timer)
  }, [])

  const retryDispatch = async (id: number) => {
    try {
      await apiFetch(`/api/resources/${id}/dispatch`, { method: 'POST' })
      notify(`资源 #${id} 已重新分配`)
      load()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  const market = useMemo(() => {
    const rows = (data?.market || []).filter((m) => cat === 'all' || m.category === cat)
    const order: Record<Heat, number> = { hot: 0, normal: 1, nearly_full: 2, paused: 3 }
    return [...rows].sort((a, b) => order[a.heat] - order[b.heat] || b.my_price - a.my_price)
  }, [data, cat])

  if (!data) {
    return <div className="py-20 text-center text-slate-500 text-sm">加载中...</div>
  }

  const { kpi, onboarding } = data
  const showOnboarding = !(onboarding.has_resource && onboarding.has_earning && onboarding.has_withdrawal)
  const delta =
    kpi.yesterday_earned_cny > 0
      ? ((kpi.today_earned_cny - kpi.yesterday_earned_cny) / kpi.yesterday_earned_cny) * 100
      : null
  const poolTotal = Math.max(1, Object.values(data.pool).reduce((a, b) => a + b, 0))
  const maxEarn = Math.max(1, ...data.trend.map((t) => t.earned_cny))
  const maxUsd = Math.max(1, ...data.trend.map((t) => t.consumed_usd))
  const trendEarn = data.trend.reduce((a, t) => a + t.earned_cny, 0)
  const trendUsd = data.trend.reduce((a, t) => a + t.consumed_usd, 0)
  const hotCount = data.market.filter((m) => m.heat === 'hot').length

  const steps = [
    { done: true, label: '注册完成' },
    { done: onboarding.has_resource, label: '提交第一个号' },
    { done: onboarding.has_earning, label: '产生第一笔收益' },
    { done: onboarding.has_withdrawal, label: '完成首次提现' },
  ]
  const nextStep = !onboarding.has_resource
    ? { text: '去上号', action: () => onGoSubmit() }
    : !onboarding.has_earning
    ? { text: '查看我的号', action: () => onGoSubmit() }
    : { text: '去提现', action: onGoFinance }

  return (
    <div className="space-y-6">
      {/* ① Onboarding */}
      {showOnboarding && (
        <div className="bg-gradient-to-r from-cyan-950/60 to-indigo-950/60 border border-cyan-800/40 rounded-xl px-5 py-4 flex flex-wrap items-center justify-between gap-4">
          <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
            <span className="text-sm font-semibold text-white">开始赚钱</span>
            {steps.map((s, i) => (
              <span key={i} className={`inline-flex items-center gap-1.5 text-xs ${s.done ? 'text-emerald-300' : 'text-slate-400'}`}>
                {s.done ? <CheckCircle2 className="w-4 h-4" /> : <Circle className="w-4 h-4" />}
                {s.label}
              </span>
            ))}
          </div>
          <button
            onClick={nextStep.action}
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-cyan-600 hover:bg-cyan-500 text-xs font-medium text-white"
          >
            {nextStep.text} <ArrowRight className="w-3.5 h-3.5" />
          </button>
        </div>
      )}

      {/* ② KPI */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-sm">
            <span>今日收益</span>
            <TrendingUp className="w-4 h-4 text-emerald-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-emerald-400">{formatMoney(kpi.today_earned_cny, currency)}</div>
          <div className="mt-1 text-xs">
            {delta === null ? (
              <span className="text-slate-500">昨日 {formatMoney(kpi.yesterday_earned_cny, currency)}</span>
            ) : (
              <span className={`inline-flex items-center gap-1 ${delta >= 0 ? 'text-emerald-400' : 'text-rose-400'}`}>
                {delta >= 0 ? <TrendingUp className="w-3 h-3" /> : <TrendingDown className="w-3 h-3" />}
                较昨日 {delta >= 0 ? '+' : ''}
                {delta.toFixed(0)}%
              </span>
            )}
          </div>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-sm">
            <span>在线号 / 总号</span>
            <Layers className="w-4 h-4 text-cyan-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">
            {kpi.running} <span className="text-sm font-normal text-slate-500">/ {kpi.total}</span>
          </div>
          <div className="mt-1 text-xs">
            {kpi.attention > 0 ? (
              <span className="text-amber-300">{kpi.attention} 个号需要处理</span>
            ) : (
              <span className="text-slate-500">全部正常</span>
            )}
          </div>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-sm">
            <span>待结算（冻结中）</span>
            <Clock className="w-4 h-4 text-amber-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-amber-300">{formatMoney(kpi.pending_cny, currency)}</div>
          <div className="mt-1 text-xs text-slate-500">
            {kpi.next_unlock_at ? `最早 ${relTime(kpi.next_unlock_at)} 解冻` : '暂无待解冻收益'}
          </div>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-sm">
            <span>可提现</span>
            <Wallet className="w-4 h-4 text-indigo-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">{formatMoney(kpi.available_cny, currency)}</div>
          <div className="mt-1 flex items-center justify-between text-xs">
            <span className="text-slate-500">
              {kpi.withdrawing_cny > 0 ? `审核中 ${formatMoney(kpi.withdrawing_cny, currency)}` : '\u00a0'}
            </span>
            <button onClick={onGoFinance} className="text-cyan-300 hover:text-cyan-200 inline-flex items-center gap-0.5">
              去提现 <ArrowRight className="w-3 h-3" />
            </button>
          </div>
        </div>
      </div>

      {/* ③ Market */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <div className="flex flex-wrap items-center justify-between gap-3 mb-4">
          <div>
            <h3 className="text-base font-semibold text-white flex items-center gap-2">
              <Flame className="w-4 h-4 text-rose-400" />
              收货行情
              {hotCount > 0 && <span className="text-xs font-normal text-rose-300">{hotCount} 类急收中</span>}
            </h3>
            <p className="text-xs text-slate-400 mt-0.5">到手价 = 号上每消耗 $1 额度你实际拿到的钱；需求热度实时更新</p>
          </div>
          <div className="flex items-center gap-2">
            <div className="flex gap-1 bg-slate-950 p-0.5 rounded-lg border border-slate-800 text-xs">
              {(['all', 'api_key', 'cloud_iam', 'sub_account'] as const).map((c) => (
                <button
                  key={c}
                  onClick={() => setCat(c)}
                  className={`px-2.5 py-1 rounded ${cat === c ? 'bg-slate-800 text-white' : 'text-slate-400 hover:text-white'}`}
                >
                  {c === 'all' ? '全部' : CATEGORY_LABELS[c]}
                </button>
              ))}
            </div>
            <button onClick={load} className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-slate-800" title="刷新">
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left">
            <thead className="text-xs text-slate-400 border-b border-slate-800">
              <tr>
                <th className="py-2.5 pr-4">资源类型</th>
                <th className="py-2.5 pr-4">到手价（每 $1）</th>
                <th className="py-2.5 pr-4">交 $100 额度约得</th>
                <th className="py-2.5 pr-4">需求热度</th>
                <th className="py-2.5 text-right">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70">
              {market.map((m) => {
                const heat = HEAT_META[m.heat]
                const paused = m.heat === 'paused'
                return (
                  <tr key={m.resource_type} className={`hover:bg-slate-800/30 ${paused ? 'opacity-60' : ''}`}>
                    <td className="py-3 pr-4">
                      <div className="font-medium text-slate-100">{m.display_name}</div>
                      <div className="text-[11px] text-slate-500">{CATEGORY_LABELS[m.category]}</div>
                    </td>
                    <td className="py-3 pr-4 font-mono font-semibold text-cyan-300">{formatMoney(m.my_price, currency, 3)}</td>
                    <td className="py-3 pr-4 font-mono text-slate-300">{formatMoney(m.my_price * 100, currency, 0)}</td>
                    <td className="py-3 pr-4">
                      <span className={`inline-flex items-center gap-1 px-2 py-0.5 text-xs rounded-full border ${heat.cls}`}>
                        {m.heat === 'hot' && <Flame className="w-3 h-3" />}
                        {heat.label}
                      </span>
                      {m.heat === 'nearly_full' && <div className="text-[11px] text-slate-500 mt-0.5">提交后可能需要排队</div>}
                    </td>
                    <td className="py-3 text-right">
                      <button
                        disabled={paused}
                        onClick={() => onGoSubmit(m.resource_type)}
                        className="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg bg-cyan-600/20 hover:bg-cyan-600/30 text-cyan-300 text-xs disabled:bg-transparent disabled:text-slate-600 disabled:cursor-not-allowed"
                      >
                        {paused ? '暂不收' : '去上号'}
                        {!paused && <ArrowRight className="w-3 h-3" />}
                      </button>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      </div>

      {/* ④ Pool + ⑤ Trend */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between mb-4">
            <h3 className="text-base font-semibold text-white">我的号池</h3>
            <button onClick={() => onGoSubmit()} className="text-xs text-cyan-300 hover:text-cyan-200 inline-flex items-center gap-0.5">
              管理全部 <ArrowRight className="w-3 h-3" />
            </button>
          </div>
          {kpi.total === 0 ? (
            <div className="py-10 text-center text-sm text-slate-500">
              还没有提交任何号
              <div>
                <button onClick={() => onGoSubmit()} className="mt-3 px-4 py-1.5 rounded-lg bg-cyan-600 hover:bg-cyan-500 text-xs text-white">
                  去上号
                </button>
              </div>
            </div>
          ) : (
            <>
              <div className="space-y-2">
                {POOL_META.map((p) => {
                  const n = data.pool[p.key] || 0
                  return (
                    <div key={p.key} className="flex items-center gap-3 text-xs">
                      <span className="w-16 text-slate-400">{p.label}</span>
                      <div className="flex-1 h-2 bg-slate-800 rounded-full overflow-hidden">
                        <div className={`h-full ${p.color}`} style={{ width: `${(n / poolTotal) * 100}%` }} />
                      </div>
                      <span className="w-6 text-right font-mono text-slate-300">{n}</span>
                    </div>
                  )
                })}
              </div>
              <div className="mt-5 border-t border-slate-800 pt-3">
                <div className="text-xs text-slate-400 mb-2 flex items-center gap-1">
                  <AlertTriangle className="w-3.5 h-3.5 text-amber-400" /> 需要处理（{kpi.attention}）
                </div>
                {data.attention.length === 0 ? (
                  <div className="text-xs text-slate-500 py-2">暂无异常，所有号运行良好</div>
                ) : (
                  <div className="space-y-1.5 max-h-44 overflow-y-auto">
                    {data.attention.map((a) => (
                      <div key={a.id} className="flex items-center justify-between gap-2 text-xs bg-slate-950/60 rounded-lg px-3 py-2">
                        <div className="min-w-0">
                          <span className="font-mono text-slate-300">#{a.id}</span>{' '}
                          <span className="text-slate-200">{RES_TYPE_LABELS[a.resource_type] || a.resource_type}</span>{' '}
                          <span className="font-mono text-slate-500">{a.masked_credential}</span>
                          <div className="text-[11px] text-slate-500 truncate">{a.hint}</div>
                        </div>
                        <div className="flex items-center gap-2 shrink-0">
                          <span className={a.status === 'idle_pool' || a.status === 'cooldown' ? 'text-amber-300' : 'text-rose-400'}>
                            {STATUS_LABEL[a.status] || a.status}
                          </span>
                          {a.status === 'idle_pool' && (
                            <button onClick={() => retryDispatch(a.id)} className="px-2 py-0.5 rounded bg-cyan-600/20 text-cyan-300 hover:bg-cyan-600/30">
                              重试分配
                            </button>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </>
          )}
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between mb-4">
            <h3 className="text-base font-semibold text-white flex items-center gap-2">
              <Activity className="w-4 h-4 text-emerald-400" /> 近 7 天收益
            </h3>
            <div className="text-xs text-slate-400">
              合计 <span className="text-emerald-400 font-mono">{formatMoney(trendEarn, currency)}</span> · 跑量{' '}
              <span className="text-cyan-300 font-mono">${trendUsd.toFixed(2)}</span>
            </div>
          </div>
          <TrendChart trend={data.trend} maxEarn={maxEarn} maxUsd={maxUsd} currency={currency} />
          <div className="mt-3 flex items-center gap-4 text-[11px] text-slate-500">
            <span className="inline-flex items-center gap-1">
              <span className="w-2.5 h-2.5 rounded-sm bg-emerald-500/80" /> 到手收益
            </span>
            <span className="inline-flex items-center gap-1">
              <span className="w-3 h-0.5 bg-cyan-400" /> 跑量 $
            </span>
          </div>
        </div>
      </div>

      {/* ⑥ Recent */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <div className="flex items-center justify-between mb-3">
          <h3 className="text-base font-semibold text-white">最近动态</h3>
          <button onClick={onGoFinance} className="text-xs text-cyan-300 hover:text-cyan-200 inline-flex items-center gap-0.5">
            全部账单 <ArrowRight className="w-3 h-3" />
          </button>
        </div>
        {data.recent.length === 0 ? (
          <div className="py-6 text-center text-xs text-slate-500">暂无动态，号开始跑量后这里会实时显示入账</div>
        ) : (
          <div className="divide-y divide-slate-800/60">
            {data.recent.map((r, i) => {
              const meta = KIND_META[r.kind] || { label: r.kind, cls: 'text-slate-300' }
              return (
                <div key={i} className="flex items-center gap-3 py-2 text-xs">
                  <span className="w-20 shrink-0 text-slate-500">{relTime(r.time)}</span>
                  <span className={`w-16 shrink-0 ${meta.cls}`}>{meta.label}</span>
                  <span className="flex-1 truncate text-slate-300" title={r.text}>
                    {r.text}
                  </span>
                  <span className={`shrink-0 font-mono ${r.amount >= 0 ? 'text-emerald-400' : 'text-rose-400'}`}>
                    {r.amount >= 0 ? '+' : '-'}
                    {formatMoney(Math.abs(r.amount), currency)}
                  </span>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}

const TrendChart: React.FC<{
  trend: OverviewData['trend']
  maxEarn: number
  maxUsd: number
  currency: 'CNY' | 'USD'
}> = ({ trend, maxEarn, maxUsd, currency }) => {
  const W = 420
  const H = 160
  const pad = { l: 8, r: 8, t: 12, b: 22 }
  const innerW = W - pad.l - pad.r
  const innerH = H - pad.t - pad.b
  const slot = innerW / trend.length
  const barW = slot * 0.5
  const points = trend
    .map((t, i) => {
      const x = pad.l + slot * i + slot / 2
      const y = pad.t + innerH - (t.consumed_usd / maxUsd) * innerH
      return `${x},${y}`
    })
    .join(' ')
  return (
    <svg viewBox={`0 0 ${W} ${H}`} className="w-full h-44">
      {[0.25, 0.5, 0.75, 1].map((f) => (
        <line key={f} x1={pad.l} x2={W - pad.r} y1={pad.t + innerH * (1 - f)} y2={pad.t + innerH * (1 - f)} stroke="#1e293b" strokeWidth="1" />
      ))}
      {trend.map((t, i) => {
        const h = (t.earned_cny / maxEarn) * innerH
        const x = pad.l + slot * i + (slot - barW) / 2
        const isToday = i === trend.length - 1
        return (
          <g key={t.date}>
            <rect x={x} y={pad.t + innerH - h} width={barW} height={Math.max(h, t.earned_cny > 0 ? 2 : 0)} rx="3" className={isToday ? 'fill-emerald-400' : 'fill-emerald-500/60'}>
              <title>{`${t.date}  收益 ${formatMoney(t.earned_cny, currency)} · 跑量 $${t.consumed_usd.toFixed(2)}`}</title>
            </rect>
            <text x={pad.l + slot * i + slot / 2} y={H - 6} textAnchor="middle" className="fill-slate-500" fontSize="10">
              {isToday ? '今天' : t.date.slice(5).replace('-', '/')}
            </text>
          </g>
        )
      })}
      <polyline points={points} fill="none" stroke="#22d3ee" strokeWidth="2" strokeLinejoin="round" />
      {trend.map((t, i) => (
        <circle key={t.date} cx={pad.l + slot * i + slot / 2} cy={pad.t + innerH - (t.consumed_usd / maxUsd) * innerH} r="2.5" fill="#22d3ee" />
      ))}
    </svg>
  )
}
