import React, { useEffect, useMemo, useState } from 'react'
import {
  Wallet,
  TrendingUp,
  TrendingDown,
  Flame,
  ArrowRight,
  CheckCircle2,
  Circle,
  AlertTriangle,
  RefreshCw,
  Activity,
  Calculator,
  ChevronDown,
  ChevronUp,
  Search,
  Megaphone,
  ShieldCheck,
  Clock,
  ArrowUpDown,
} from 'lucide-react'
import { apiFetch, CATEGORY_LABELS, formatMoney, RES_TYPE_LABELS } from '../api/client'
import { EarningsCalculatorModal } from './EarningsCalculatorModal'

type Heat = 'hot' | 'normal' | 'nearly_full' | 'paused'

interface MarketRow {
  resource_type: string
  display_name: string
  category: 'api_key' | 'cloud_iam' | 'sub_account'
  my_price: number
  heat: Heat
  settle_days: number
  guide: string
}

interface PriceChange {
  id: number
  resource_type: string
  display_name: string
  old_price: number
  new_price: number
  reason: string
  created_at: string
}

interface Announcement {
  id: number
  title: string
  content: string
  level: 'info' | 'warning' | 'urgent'
  created_at: string
}

interface OverviewData {
  settle_fx: number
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
  price_changes: PriceChange[]
  announcements: Announcement[]
}

interface Props {
  currency: 'CNY' | 'USD'
  onGoSubmit: (resourceType?: string) => void
  onGoFinance: () => void
  notify: (msg: string, isErr?: boolean) => void
}

const HEAT_META: Record<Heat, { label: string; cls: string }> = {
  hot: {
    label: '急收',
    cls: 'bg-rose-50 text-rose-600 border-rose-200 dark:bg-rose-500/15 dark:text-rose-300 dark:border-rose-500/30',
  },
  normal: {
    label: '正常收货',
    cls: 'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-500/15 dark:text-emerald-300 dark:border-emerald-500/30',
  },
  nearly_full: {
    label: '即将饱和',
    cls: 'bg-amber-50 text-amber-700 border-amber-200 dark:bg-amber-500/15 dark:text-amber-300 dark:border-amber-500/30',
  },
  paused: {
    label: '暂停收货',
    cls: 'bg-slate-100 text-slate-500 border-slate-200 dark:bg-slate-800 dark:text-slate-500 dark:border-slate-700',
  },
}

const POOL_META: { key: string; label: string; color: string }[] = [
  { key: 'running', label: '运行中', color: 'bg-emerald-500' },
  { key: 'cooldown', label: '冷却中', color: 'bg-amber-400' },
  { key: 'idle_pool', label: '待分配', color: 'bg-cyan-500' },
  { key: 'exhausted', label: '已耗尽', color: 'bg-slate-400 dark:bg-slate-500' },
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
  earn: { label: '跑量入账', cls: 'text-emerald-600 dark:text-emerald-400' },
  spread: { label: '级差佣金', cls: 'text-indigo-600 dark:text-indigo-300' },
  unlock: { label: '解冻', cls: 'text-cyan-600 dark:text-cyan-300' },
  withdraw: { label: '提现', cls: 'text-amber-600 dark:text-amber-300' },
  refund: { label: '退回', cls: 'text-cyan-600 dark:text-cyan-300' },
  clawback: { label: '冲正', cls: 'text-rose-600 dark:text-rose-400' },
}

const ANN_BADGE: Record<string, { label: string; cls: string }> = {
  urgent: { label: '重要', cls: 'bg-rose-50 text-rose-600 border-rose-200 dark:bg-rose-500/15 dark:text-rose-300 dark:border-rose-500/30' },
  warning: { label: '提醒', cls: 'bg-amber-50 text-amber-700 border-amber-200 dark:bg-amber-500/15 dark:text-amber-300 dark:border-amber-500/30' },
  info: { label: '公告', cls: 'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-500/15 dark:text-emerald-300 dark:border-emerald-500/30' },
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
  const [hotOnly, setHotOnly] = useState(false)
  const [sortBy, setSortBy] = useState<'heat' | 'price'>('heat')
  const [search, setSearch] = useState('')
  const [expandedType, setExpandedType] = useState<string | null>(null)
  const [calcOpen, setCalcOpen] = useState(false)
  const [calcType, setCalcType] = useState<string | undefined>(undefined)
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

  const allMarket = data?.market || []
  const settleFx = data?.settle_fx && data.settle_fx > 0 ? data.settle_fx : 6.72

  const catCounts = useMemo(() => {
    const c = { all: allMarket.length, api_key: 0, cloud_iam: 0, sub_account: 0 }
    for (const m of allMarket) c[m.category] = (c[m.category] || 0) + 1
    return c
  }, [allMarket])

  const hotItems = useMemo(
    () => [...allMarket].filter((m) => m.heat === 'hot').sort((a, b) => b.my_price - a.my_price),
    [allMarket],
  )

  const market = useMemo(() => {
    const q = search.trim().toLowerCase()
    const rows = allMarket.filter((m) => {
      if (cat !== 'all' && m.category !== cat) return false
      if (hotOnly && m.heat !== 'hot') return false
      if (q && !m.display_name.toLowerCase().includes(q) && !m.resource_type.toLowerCase().includes(q)) return false
      return true
    })
    const order: Record<Heat, number> = { hot: 0, normal: 1, nearly_full: 2, paused: 3 }
    return [...rows].sort((a, b) =>
      sortBy === 'price'
        ? b.my_price - a.my_price
        : order[a.heat] - order[b.heat] || b.my_price - a.my_price,
    )
  }, [allMarket, cat, hotOnly, search, sortBy])

  if (!data) {
    return <div className="py-20 text-center text-slate-500 dark:text-slate-400 text-sm">正在加载行情与收益数据...</div>
  }

  const { kpi, onboarding } = data
  const showOnboarding = !(onboarding.has_resource && onboarding.has_earning && onboarding.has_withdrawal)
  const delta =
    kpi.yesterday_earned_cny > 0
      ? ((kpi.today_earned_cny - kpi.yesterday_earned_cny) / kpi.yesterday_earned_cny) * 100
      : null
  const activeCount = allMarket.filter((m) => m.heat !== 'paused').length
  const poolTotal = Math.max(1, Object.values(data.pool).reduce((a, b) => a + b, 0))
  const maxEarn = Math.max(1, ...data.trend.map((t) => t.earned_cny))
  const maxUsd = Math.max(1, ...data.trend.map((t) => t.consumed_usd))
  const trendEarn = data.trend.reduce((a, t) => a + t.earned_cny, 0)
  const trendUsd = data.trend.reduce((a, t) => a + t.consumed_usd, 0)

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

  const cardCls =
    'bg-white dark:bg-[#111827] border border-slate-200/80 dark:border-slate-800 rounded-2xl shadow-sm dark:shadow-none transition-colors'

  return (
    <div className="space-y-5">
      {/* ① Hero Card */}
      <div className={`${cardCls} px-5 py-4 flex flex-wrap items-center justify-between gap-4`}>
        <div>
          <div className="flex flex-wrap items-center gap-2.5">
            <h2 className="text-xl font-bold tracking-tight text-slate-900 dark:text-white">今日收货行情</h2>
            <span className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-xs font-medium bg-emerald-50 text-emerald-700 border border-emerald-200 dark:bg-emerald-500/15 dark:text-emerald-300 dark:border-emerald-500/30">
              <span className="w-2 h-2 rounded-full bg-emerald-500 animate-pulse" />
              {activeCount} 类在收 · 每 30s 同步
            </span>
          </div>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
            每行同时标明人民币到手价与折合 USDT（参考结算汇率 ÷{settleFx.toFixed(2)}），点击任意行查看上号须知与结算周期
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-4">
          <div className="flex items-center gap-5 border-r border-slate-200 dark:border-slate-800 pr-5">
            <div>
              <div className="text-[11px] text-slate-500 dark:text-slate-400">正在急收</div>
              <div className="text-base font-bold font-mono tabular-nums text-rose-600 dark:text-rose-400">
                {hotItems.length} 类
              </div>
            </div>
            <div>
              <div className="text-[11px] text-slate-500 dark:text-slate-400">我的在线号</div>
              <div className="text-base font-bold font-mono tabular-nums text-slate-900 dark:text-white">
                {kpi.running}
                <span className="text-xs font-normal text-slate-400"> / {kpi.total}</span>
              </div>
            </div>
            <div>
              <div className="text-[11px] text-slate-500 dark:text-slate-400">今日到手</div>
              <div className="text-base font-bold font-mono tabular-nums text-emerald-600 dark:text-emerald-400">
                {formatMoney(kpi.today_earned_cny, currency)}
              </div>
            </div>
          </div>

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => {
                setCalcType(undefined)
                setCalcOpen(true)
              }}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-full bg-slate-900 hover:bg-slate-800 dark:bg-emerald-500 dark:hover:bg-emerald-400 text-white dark:text-slate-950 text-xs font-semibold transition"
            >
              <Calculator className="w-3.5 h-3.5" />
              收益计算器
            </button>
            <button
              type="button"
              onClick={load}
              className="p-2 rounded-full bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 transition"
              title="立即刷新行情"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>
        </div>
      </div>

      {/* ② 急收雷达 (Horizontal Scrollable Ticker) */}
      {hotItems.length > 0 && (
        <div className={`${cardCls} px-4 py-3.5 space-y-2.5`}>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-200">
              <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300 font-semibold">
                <span className="w-1.5 h-1.5 rounded-full bg-emerald-500 animate-pulse" />
                急收雷达
              </span>
              <span className="text-slate-500 dark:text-slate-400">
                当前 {hotItems.length} 类资源高需求放量，优先上号即刻跑量
              </span>
            </div>
            <button
              type="button"
              onClick={() => setHotOnly(!hotOnly)}
              className={`inline-flex items-center gap-1 px-3 py-1 rounded-full text-xs font-medium transition ${
                hotOnly
                  ? 'bg-slate-900 text-white dark:bg-emerald-500 dark:text-slate-950'
                  : 'bg-slate-100 text-slate-600 hover:bg-slate-200 dark:bg-slate-800 dark:text-slate-300'
              }`}
            >
              <Flame className="w-3 h-3" />
              {hotOnly ? '已筛选急收' : '仅看急收'}
            </button>
          </div>

          <div className="flex gap-2.5 overflow-x-auto pb-1">
            {hotItems.map((m) => (
              <button
                key={m.resource_type}
                type="button"
                onClick={() => onGoSubmit(m.resource_type)}
                className="shrink-0 flex items-center gap-2.5 px-3.5 py-2 rounded-full bg-slate-50 hover:bg-emerald-50/70 dark:bg-slate-900/80 dark:hover:bg-slate-800 border border-slate-200/80 dark:border-slate-700/80 transition text-left"
              >
                <span className="text-xs font-semibold text-slate-800 dark:text-slate-100">{m.display_name}</span>
                <span className="text-xs font-mono tabular-nums font-bold text-emerald-600 dark:text-emerald-400">
                  ¥{m.my_price.toFixed(2)}/刀
                </span>
                <span className="text-[11px] font-mono tabular-nums text-slate-500 dark:text-slate-400">
                  ≈{(m.my_price / settleFx).toFixed(3)}U
                </span>
              </button>
            ))}
          </div>
        </div>
      )}

      {/* ③ Onboarding Bar */}
      {showOnboarding && (
        <div className="rounded-2xl bg-emerald-50/80 dark:bg-emerald-950/30 border border-emerald-200 dark:border-emerald-800/50 px-5 py-3.5 flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-x-5 gap-y-1.5">
            <span className="text-xs font-semibold text-emerald-900 dark:text-emerald-200">新手进度</span>
            {steps.map((s, i) => (
              <span
                key={i}
                className={`inline-flex items-center gap-1.5 text-xs ${
                  s.done
                    ? 'text-emerald-700 dark:text-emerald-300 font-medium'
                    : 'text-slate-500 dark:text-slate-400'
                }`}
              >
                {s.done ? <CheckCircle2 className="w-3.5 h-3.5" /> : <Circle className="w-3.5 h-3.5" />}
                {s.label}
              </span>
            ))}
          </div>
          <button
            type="button"
            onClick={nextStep.action}
            className="inline-flex items-center gap-1 px-3.5 py-1.5 rounded-full bg-slate-900 hover:bg-slate-800 dark:bg-emerald-500 dark:hover:bg-emerald-400 text-white dark:text-slate-950 text-xs font-semibold"
          >
            {nextStep.text} <ArrowRight className="w-3.5 h-3.5" />
          </button>
        </div>
      )}

      {/* ④ Asymmetric 70/30 Main Grid */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
        {/* LEFT COLUMN (70%) */}
        <div className="lg:col-span-8 space-y-6">
          {/* Market Table */}
          <div className={`${cardCls} overflow-hidden`}>
            {/* Filter Bar */}
            <div className="p-4 border-b border-slate-200/80 dark:border-slate-800 flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-1.5">
                {(['all', 'api_key', 'cloud_iam', 'sub_account'] as const).map((c) => (
                  <button
                    key={c}
                    type="button"
                    onClick={() => setCat(c)}
                    className={`px-3 py-1.5 rounded-full text-xs font-medium transition ${
                      cat === c
                        ? 'bg-slate-900 text-white dark:bg-emerald-500 dark:text-slate-950 font-semibold'
                        : 'bg-slate-100 text-slate-600 hover:bg-slate-200 dark:bg-slate-800/80 dark:text-slate-300 dark:hover:bg-slate-700'
                    }`}
                  >
                    {c === 'all' ? '全部' : CATEGORY_LABELS[c]}{' '}
                    <span className="font-mono opacity-75">{catCounts[c]}</span>
                  </button>
                ))}
              </div>

              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setSortBy(sortBy === 'heat' ? 'price' : 'heat')}
                  className="inline-flex items-center gap-1 px-3 py-1.5 rounded-full bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-xs text-slate-700 dark:text-slate-300"
                >
                  <ArrowUpDown className="w-3 h-3" />
                  {sortBy === 'heat' ? '按热度' : '按单价'}
                </button>
                <div className="relative">
                  <Search className="w-3.5 h-3.5 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
                  <input
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    placeholder="搜资源类型..."
                    className="w-36 sm:w-44 pl-8 pr-3 py-1.5 rounded-full bg-slate-100 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-xs text-slate-900 dark:text-white placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-emerald-500/30"
                  />
                </div>
              </div>
            </div>

            {/* Table */}
            <div className="overflow-x-auto">
              <table className="w-full text-sm text-left">
                <thead className="text-xs text-slate-500 dark:text-slate-400 bg-slate-50/80 dark:bg-slate-900/50 border-b border-slate-200/80 dark:border-slate-800">
                  <tr>
                    <th className="py-2.5 pl-4 pr-3 font-medium">资源类型</th>
                    <th className="py-2.5 pr-3 font-medium">到手价 (¥ / U)</th>
                    <th className="py-2.5 pr-3 font-medium">跑 $100 约得</th>
                    <th className="py-2.5 pr-3 font-medium">需求热度</th>
                    <th className="py-2.5 pr-4 text-right font-medium">操作</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800/70">
                  {market.map((m) => {
                    const heat = HEAT_META[m.heat]
                    const paused = m.heat === 'paused'
                    const isOpen = expandedType === m.resource_type
                    const uPerUsd = m.my_price / settleFx
                    const rmb100 = m.my_price * 100
                    const u100 = uPerUsd * 100

                    return (
                      <React.Fragment key={m.resource_type}>
                        <tr
                          onClick={() => setExpandedType(isOpen ? null : m.resource_type)}
                          className={`cursor-pointer hover:bg-slate-50 dark:hover:bg-slate-800/40 transition-colors ${
                            paused ? 'opacity-60' : ''
                          }`}
                        >
                          <td className="py-3 pl-4 pr-3">
                            <div className="font-semibold text-slate-900 dark:text-slate-100">{m.display_name}</div>
                            <div className="text-[11px] text-slate-500 dark:text-slate-400 mt-0.5 flex items-center gap-1.5">
                              <span>{CATEGORY_LABELS[m.category]}</span>
                              <span>·</span>
                              <span className="font-mono">T+{m.settle_days || 1}</span>
                            </div>
                          </td>
                          <td className="py-3 pr-3 font-mono tabular-nums">
                            <div className="font-bold text-slate-900 dark:text-white">¥{m.my_price.toFixed(3)}/刀</div>
                            <div className="text-[11px] font-medium text-emerald-600 dark:text-emerald-400">
                              实得 {uPerUsd.toFixed(3)} U/刀
                            </div>
                          </td>
                          <td className="py-3 pr-3 font-mono tabular-nums">
                            <div className="text-slate-800 dark:text-slate-200 font-medium">¥{rmb100.toFixed(0)}</div>
                            <div className="text-[11px] text-slate-500 dark:text-slate-400">≈ {u100.toFixed(1)} U</div>
                          </td>
                          <td className="py-3 pr-3">
                            <span className={`inline-flex items-center gap-1 px-2.5 py-0.5 text-xs font-medium rounded-full border ${heat.cls}`}>
                              {m.heat === 'hot' && <Flame className="w-3 h-3" />}
                              {heat.label}
                            </span>
                            {m.heat === 'nearly_full' && (
                              <div className="text-[11px] text-amber-600 dark:text-amber-400 mt-0.5">可能需排队</div>
                            )}
                          </td>
                          <td className="py-3 pr-4 text-right">
                            <div className="inline-flex items-center gap-1.5" onClick={(e) => e.stopPropagation()}>
                              <button
                                type="button"
                                disabled={paused}
                                onClick={() => onGoSubmit(m.resource_type)}
                                className="inline-flex items-center gap-1 px-3 py-1.5 rounded-full bg-slate-900 hover:bg-slate-800 dark:bg-emerald-500 dark:hover:bg-emerald-400 text-white dark:text-slate-950 text-xs font-semibold disabled:bg-slate-200 disabled:text-slate-400 dark:disabled:bg-slate-800 dark:disabled:text-slate-600 disabled:cursor-not-allowed transition"
                              >
                                {paused ? '暂不收' : '去上号'}
                              </button>
                              <button
                                type="button"
                                onClick={() => setExpandedType(isOpen ? null : m.resource_type)}
                                className="p-1.5 rounded-full text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800"
                                title="展开上号须知"
                              >
                                {isOpen ? <ChevronUp className="w-4 h-4" /> : <ChevronDown className="w-4 h-4" />}
                              </button>
                            </div>
                          </td>
                        </tr>

                        {isOpen && (
                          <tr className="bg-slate-50/90 dark:bg-slate-900/60">
                            <td colSpan={5} className="px-5 py-4">
                              <div className="space-y-3 text-xs">
                                <div className="rounded-xl bg-amber-50/80 dark:bg-amber-500/10 border border-amber-200/80 dark:border-amber-500/20 px-3.5 py-2.5 text-amber-900 dark:text-amber-200">
                                  <span className="font-semibold">上号须知：</span>
                                  {m.guide || '按对应格式提交凭证，校验通过后自动分配跑量。'}
                                </div>
                                <div className="flex flex-wrap items-center justify-between gap-3">
                                  <div className="flex flex-wrap items-center gap-4 text-slate-600 dark:text-slate-300 font-mono tabular-nums">
                                    <span>
                                      换算：¥{m.my_price.toFixed(3)} ÷ {settleFx.toFixed(2)} ={' '}
                                      <strong className="text-emerald-600 dark:text-emerald-400">
                                        {uPerUsd.toFixed(3)} U/刀
                                      </strong>
                                    </span>
                                    <span>结算周期：T+{m.settle_days || 1} 对账解冻</span>
                                  </div>
                                  <div className="flex items-center gap-2">
                                    <button
                                      type="button"
                                      onClick={() => {
                                        setCalcType(m.resource_type)
                                        setCalcOpen(true)
                                      }}
                                      className="inline-flex items-center gap-1 px-3 py-1 rounded-full bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-700"
                                    >
                                      <Calculator className="w-3 h-3" /> 试算收益
                                    </button>
                                    {!paused && (
                                      <button
                                        type="button"
                                        onClick={() => onGoSubmit(m.resource_type)}
                                        className="inline-flex items-center gap-1 px-3 py-1 rounded-full bg-emerald-600 hover:bg-emerald-500 text-white font-medium"
                                      >
                                        立即提交此类资源 <ArrowRight className="w-3 h-3" />
                                      </button>
                                    )}
                                  </div>
                                </div>
                              </div>
                            </td>
                          </tr>
                        )}
                      </React.Fragment>
                    )
                  })}
                  {market.length === 0 && (
                    <tr>
                      <td colSpan={5} className="py-10 text-center text-xs text-slate-500 dark:text-slate-400">
                        没有匹配的收货类型，试试清除搜索或切换分类
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
          </div>

          {/* Pool + 7-Day Trend */}
          <div className="grid grid-cols-1 md:grid-cols-2 gap-5">
            {/* My Pool */}
            <div className={`${cardCls} p-5`}>
              <div className="flex items-center justify-between mb-4">
                <h3 className="text-sm font-semibold text-slate-900 dark:text-white">我的号池状态</h3>
                <button
                  type="button"
                  onClick={() => onGoSubmit()}
                  className="text-xs text-emerald-600 dark:text-emerald-400 hover:underline inline-flex items-center gap-0.5"
                >
                  管理全部 <ArrowRight className="w-3 h-3" />
                </button>
              </div>
              {kpi.total === 0 ? (
                <div className="py-8 text-center text-xs text-slate-500 dark:text-slate-400">
                  还没有提交任何号
                  <div>
                    <button
                      type="button"
                      onClick={() => onGoSubmit()}
                      className="mt-3 px-4 py-1.5 rounded-full bg-slate-900 dark:bg-emerald-500 text-white dark:text-slate-950 font-semibold"
                    >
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
                          <span className="w-16 text-slate-500 dark:text-slate-400">{p.label}</span>
                          <div className="flex-1 h-2 bg-slate-100 dark:bg-slate-800 rounded-full overflow-hidden">
                            <div className={`h-full ${p.color}`} style={{ width: `${(n / poolTotal) * 100}%` }} />
                          </div>
                          <span className="w-6 text-right font-mono tabular-nums text-slate-700 dark:text-slate-300">
                            {n}
                          </span>
                        </div>
                      )
                    })}
                  </div>
                  <div className="mt-4 border-t border-slate-100 dark:border-slate-800 pt-3">
                    <div className="text-xs text-slate-500 dark:text-slate-400 mb-2 flex items-center gap-1">
                      <AlertTriangle className="w-3.5 h-3.5 text-amber-500" /> 需要处理（{kpi.attention}）
                    </div>
                    {data.attention.length === 0 ? (
                      <div className="text-xs text-slate-400 py-1">全部运行良好，暂无异常</div>
                    ) : (
                      <div className="space-y-1.5 max-h-40 overflow-y-auto">
                        {data.attention.map((a) => (
                          <div
                            key={a.id}
                            className="flex items-center justify-between gap-2 text-xs bg-slate-50 dark:bg-slate-900/70 rounded-xl px-3 py-2"
                          >
                            <div className="min-w-0">
                              <span className="font-mono text-slate-700 dark:text-slate-200">#{a.id}</span>{' '}
                              <span className="text-slate-700 dark:text-slate-300">
                                {RES_TYPE_LABELS[a.resource_type] || a.resource_type}
                              </span>
                              <div className="text-[11px] text-slate-500 truncate">{a.hint}</div>
                            </div>
                            <div className="flex items-center gap-2 shrink-0">
                              <span
                                className={
                                  a.status === 'idle_pool' || a.status === 'cooldown'
                                    ? 'text-amber-600 dark:text-amber-300'
                                    : 'text-rose-600 dark:text-rose-400'
                                }
                              >
                                {STATUS_LABEL[a.status] || a.status}
                              </span>
                              {a.status === 'idle_pool' && (
                                <button
                                  type="button"
                                  onClick={() => retryDispatch(a.id)}
                                  className="px-2 py-0.5 rounded-full bg-emerald-50 dark:bg-emerald-500/20 text-emerald-700 dark:text-emerald-300"
                                >
                                  重试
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

            {/* 7-Day Trend */}
            <div className={`${cardCls} p-5`}>
              <div className="flex items-center justify-between mb-3">
                <h3 className="text-sm font-semibold text-slate-900 dark:text-white flex items-center gap-1.5">
                  <Activity className="w-4 h-4 text-emerald-600 dark:text-emerald-400" /> 近 7 天收益
                </h3>
                <div className="text-xs text-slate-500 dark:text-slate-400 font-mono tabular-nums">
                  <span className="text-emerald-600 dark:text-emerald-400 font-semibold">
                    {formatMoney(trendEarn, currency)}
                  </span>{' '}
                  · ${trendUsd.toFixed(2)}
                </div>
              </div>
              <TrendChart trend={data.trend} maxEarn={maxEarn} maxUsd={maxUsd} currency={currency} />
              <div className="mt-2 flex items-center gap-4 text-[11px] text-slate-500 dark:text-slate-400">
                <span className="inline-flex items-center gap-1">
                  <span className="w-2.5 h-2.5 rounded-sm bg-emerald-500" /> 到手收益
                </span>
                <span className="inline-flex items-center gap-1">
                  <span className="w-3 h-0.5 bg-cyan-500" /> 跑量 $
                </span>
              </div>
            </div>
          </div>

          {/* Recent Activity */}
          <div className={`${cardCls} p-5`}>
            <div className="flex items-center justify-between mb-3">
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white">最近收益与动态</h3>
              <button
                type="button"
                onClick={onGoFinance}
                className="text-xs text-emerald-600 dark:text-emerald-400 hover:underline inline-flex items-center gap-0.5"
              >
                全部账单 <ArrowRight className="w-3 h-3" />
              </button>
            </div>
            {data.recent.length === 0 ? (
              <div className="py-6 text-center text-xs text-slate-400">暂无动态，号开始跑量后这里会实时显示入账</div>
            ) : (
              <div className="divide-y divide-slate-100 dark:divide-slate-800/60">
                {data.recent.map((r, i) => {
                  const meta = KIND_META[r.kind] || { label: r.kind, cls: 'text-slate-500' }
                  return (
                    <div key={i} className="flex items-center gap-3 py-2 text-xs">
                      <span className="w-20 shrink-0 text-slate-400 font-mono">{relTime(r.time)}</span>
                      <span className={`w-16 shrink-0 font-medium ${meta.cls}`}>{meta.label}</span>
                      <span className="flex-1 truncate text-slate-700 dark:text-slate-300" title={r.text}>
                        {r.text}
                      </span>
                      <span
                        className={`shrink-0 font-mono tabular-nums font-semibold ${
                          r.amount >= 0 ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'
                        }`}
                      >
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

        {/* RIGHT STICKY SIDEBAR (30%) */}
        <aside className="lg:col-span-4 lg:sticky lg:top-20 space-y-5">
          {/* My Earnings Card */}
          <div className={`${cardCls} p-5 space-y-4`}>
            <div className="flex items-center justify-between">
              <span className="text-sm font-semibold text-slate-900 dark:text-white flex items-center gap-1.5">
                <Wallet className="w-4 h-4 text-emerald-600 dark:text-emerald-400" />
                我的收益
              </span>
              {delta !== null ? (
                <span
                  className={`inline-flex items-center gap-0.5 text-xs font-mono ${
                    delta >= 0 ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'
                  }`}
                >
                  {delta >= 0 ? <TrendingUp className="w-3 h-3" /> : <TrendingDown className="w-3 h-3" />}
                  较昨日 {delta >= 0 ? '+' : ''}
                  {delta.toFixed(0)}%
                </span>
              ) : (
                <span className="text-xs text-slate-400 font-mono">
                  昨日 {formatMoney(kpi.yesterday_earned_cny, currency)}
                </span>
              )}
            </div>

            <div className="rounded-xl bg-emerald-50/70 dark:bg-emerald-500/10 border border-emerald-200/70 dark:border-emerald-500/20 p-3.5">
              <div className="text-xs text-emerald-700 dark:text-emerald-300">今日到手收益</div>
              <div className="mt-1 text-2xl font-bold font-mono tabular-nums text-emerald-700 dark:text-emerald-400">
                {formatMoney(kpi.today_earned_cny, currency)}
              </div>
              <div className="mt-0.5 text-[11px] font-mono tabular-nums text-emerald-600/80 dark:text-emerald-300/70">
                ≈ {(kpi.today_earned_cny / settleFx).toFixed(2)} USDT
              </div>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div className="rounded-xl bg-slate-50 dark:bg-slate-900/70 border border-slate-200/80 dark:border-slate-800 p-3">
                <div className="text-[11px] text-slate-500 dark:text-slate-400 flex items-center gap-1">
                  <Clock className="w-3 h-3 text-amber-500" /> 待结算冻结
                </div>
                <div className="mt-1 text-base font-bold font-mono tabular-nums text-amber-600 dark:text-amber-300">
                  {formatMoney(kpi.pending_cny, currency)}
                </div>
                <div className="text-[10px] text-slate-400 mt-0.5 truncate">
                  {kpi.next_unlock_at ? `最早 ${relTime(kpi.next_unlock_at)} 解冻` : '暂无冻结'}
                </div>
              </div>

              <div className="rounded-xl bg-slate-50 dark:bg-slate-900/70 border border-slate-200/80 dark:border-slate-800 p-3">
                <div className="text-[11px] text-slate-500 dark:text-slate-400">可提现余额</div>
                <div className="mt-1 text-base font-bold font-mono tabular-nums text-slate-900 dark:text-white">
                  {formatMoney(kpi.available_cny, currency)}
                </div>
                <div className="text-[10px] text-slate-400 mt-0.5">
                  {kpi.withdrawing_cny > 0 ? `提现中 ${formatMoney(kpi.withdrawing_cny, currency)}` : '随时可提'}
                </div>
              </div>
            </div>

            <button
              type="button"
              onClick={onGoFinance}
              className="w-full py-2.5 rounded-full bg-slate-900 hover:bg-slate-800 dark:bg-emerald-500 dark:hover:bg-emerald-400 text-white dark:text-slate-950 text-xs font-semibold transition flex items-center justify-center gap-1.5"
            >
              前往提现与对账 <ArrowRight className="w-3.5 h-3.5" />
            </button>
          </div>

          {/* Price Changes Card */}
          <div className={`${cardCls} p-5`}>
            <div className="flex items-center justify-between mb-3">
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white flex items-center gap-1.5">
                <TrendingUp className="w-4 h-4 text-emerald-600 dark:text-emerald-400" />
                调价动态
              </h3>
              <span className="text-[11px] text-slate-400">全程留痕</span>
            </div>
            {(data.price_changes || []).length === 0 ? (
              <div className="py-4 text-center text-xs text-slate-400">近期暂无调价记录</div>
            ) : (
              <div className="space-y-2.5">
                {data.price_changes.map((pc) => {
                  const diff = pc.new_price - pc.old_price
                  const up = diff >= 0
                  return (
                    <div
                      key={pc.id}
                      className="rounded-xl bg-slate-50 dark:bg-slate-900/60 border border-slate-100 dark:border-slate-800 px-3 py-2.5 text-xs"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="font-medium text-slate-800 dark:text-slate-200 truncate">{pc.display_name}</span>
                        <span
                          className={`shrink-0 font-mono tabular-nums font-semibold ${
                            up ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'
                          }`}
                        >
                          {up ? '↑' : '↓'}¥{Math.abs(diff).toFixed(3)}
                        </span>
                      </div>
                      <div className="mt-1 flex items-center justify-between text-[11px] font-mono tabular-nums text-slate-500 dark:text-slate-400">
                        <span>
                          ¥{pc.old_price.toFixed(3)} →{' '}
                          <strong className="text-slate-800 dark:text-slate-200">¥{pc.new_price.toFixed(3)}</strong>
                        </span>
                        <span>{relTime(pc.created_at)}</span>
                      </div>
                      {pc.reason && <div className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">{pc.reason}</div>}
                    </div>
                  )
                })}
              </div>
            )}
          </div>

          {/* Announcements Card */}
          <div className={`${cardCls} p-5`}>
            <div className="flex items-center justify-between mb-3">
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white flex items-center gap-1.5">
                <Megaphone className="w-4 h-4 text-amber-500" />
                平台公告
              </h3>
            </div>
            {(data.announcements || []).length === 0 ? (
              <div className="py-4 text-center text-xs text-slate-400">暂无公告</div>
            ) : (
              <div className="space-y-2.5">
                {data.announcements.map((a) => {
                  const badge = ANN_BADGE[a.level] || ANN_BADGE.info
                  return (
                    <div
                      key={a.id}
                      className="rounded-xl bg-slate-50 dark:bg-slate-900/60 border border-slate-100 dark:border-slate-800 p-3 space-y-1"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className={`px-2 py-0.5 text-[10px] font-semibold rounded-full border ${badge.cls}`}>
                          {badge.label}
                        </span>
                        <span className="text-[10px] text-slate-400 font-mono">{relTime(a.created_at)}</span>
                      </div>
                      <div className="text-xs font-semibold text-slate-900 dark:text-slate-100">{a.title}</div>
                      <div className="text-[11px] leading-relaxed text-slate-600 dark:text-slate-400">{a.content}</div>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        </aside>
      </div>

      {/* ⑤ Trust Footer Strip */}
      <div className="rounded-2xl bg-white/80 dark:bg-[#111827]/80 border border-slate-200/80 dark:border-slate-800 px-5 py-3 flex flex-wrap items-center justify-between gap-2 text-xs text-slate-500 dark:text-slate-400">
        <span className="inline-flex items-center gap-1.5 font-medium text-slate-700 dark:text-slate-300">
          <ShieldCheck className="w-4 h-4 text-emerald-600 dark:text-emerald-400" />
          凭证 AES-256-GCM 加密存储 · HMAC-SHA256 指纹查重防重复 · T+N 对账解冻 · 调价全程留痕可查
        </span>
        <span className="font-mono text-[11px]">参考结算汇率 ÷{settleFx.toFixed(2)}</span>
      </div>

      <EarningsCalculatorModal
        open={calcOpen}
        onClose={() => setCalcOpen(false)}
        market={allMarket}
        defaultFx={settleFx}
        initialType={calcType}
      />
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
  const H = 150
  const pad = { l: 8, r: 8, t: 12, b: 22 }
  const innerW = W - pad.l - pad.r
  const innerH = H - pad.t - pad.b
  const slot = innerW / Math.max(1, trend.length)
  const barW = slot * 0.48
  const points = trend
    .map((t, i) => {
      const x = pad.l + slot * i + slot / 2
      const y = pad.t + innerH - (t.consumed_usd / maxUsd) * innerH
      return `${x},${y}`
    })
    .join(' ')

  return (
    <svg viewBox={`0 0 ${W} ${H}`} className="w-full h-40">
      {[0.25, 0.5, 0.75, 1].map((f) => (
        <line
          key={f}
          x1={pad.l}
          x2={W - pad.r}
          y1={pad.t + innerH * (1 - f)}
          y2={pad.t + innerH * (1 - f)}
          className="stroke-slate-200 dark:stroke-slate-800"
          strokeWidth="1"
        />
      ))}
      {trend.map((t, i) => {
        const h = (t.earned_cny / maxEarn) * innerH
        const x = pad.l + slot * i + (slot - barW) / 2
        const isToday = i === trend.length - 1
        return (
          <g key={t.date}>
            <rect
              x={x}
              y={pad.t + innerH - h}
              width={barW}
              height={Math.max(h, t.earned_cny > 0 ? 2 : 0)}
              rx="3"
              className={isToday ? 'fill-emerald-500' : 'fill-emerald-500/50'}
            >
              <title>{`${t.date}  收益 ${formatMoney(t.earned_cny, currency)} · 跑量 $${t.consumed_usd.toFixed(2)}`}</title>
            </rect>
            <text
              x={pad.l + slot * i + slot / 2}
              y={H - 5}
              textAnchor="middle"
              className="fill-slate-400"
              fontSize="10"
            >
              {isToday ? '今天' : t.date.slice(5).replace('-', '/')}
            </text>
          </g>
        )
      })}
      <polyline points={points} fill="none" stroke="#06b6d4" strokeWidth="2" strokeLinejoin="round" />
      {trend.map((t, i) => (
        <circle
          key={t.date}
          cx={pad.l + slot * i + slot / 2}
          cy={pad.t + innerH - (t.consumed_usd / maxUsd) * innerH}
          r="2.5"
          fill="#06b6d4"
        />
      ))}
    </svg>
  )
}
