import React from 'react'
import { RefreshCw, TrendingUp, Activity, Wallet, Layers } from 'lucide-react'
import {
  Accounts,
  CATEGORY_LABELS,
  formatMoney,
  MyPriceRow,
  RES_TYPE_LABELS,
  UpstreamQuote,
  User,
} from '../api/client'

interface Props {
  user: User
  stats: any
  accounts: Accounts
  pricing: MyPriceRow[]
  quotes: UpstreamQuote[]
  currency: 'CNY' | 'USD'
  onRefreshQuotes: () => void
  onPollUsage: () => void
  busy: boolean
}

export const OverviewPanel: React.FC<Props> = ({
  user,
  stats,
  accounts,
  pricing,
  quotes,
  currency,
  onRefreshQuotes,
  onPollUsage,
  busy,
}) => {
  return (
    <div className="space-y-6">
      {/* KPI Cards */}
      <div className="grid grid-cols-1 md:grid-cols-4 gap-4">
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-sm">
            <span>在线可调度 / 总资源数</span>
            <Layers className="w-4 h-4 text-cyan-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">
            {stats?.running_resources ?? 0}{' '}
            <span className="text-sm font-normal text-slate-400">/ {stats?.total_resources ?? 0}</span>
          </div>
          <div className="mt-1 text-xs text-slate-500">覆盖官Key / 云IAM / 订阅RT三类号池</div>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-sm">
            <span>累计跑量消耗 (官方美金口径)</span>
            <Activity className="w-4 h-4 text-emerald-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-emerald-400">
            ${Number(stats?.total_usd ?? 0).toFixed(2)}
          </div>
          <div className="mt-1 text-xs text-slate-500">含已退役账号历史产值（不丢失）</div>
          {Number(stats?.reconcile_alerts ?? 0) > 0 && (
            <div className="mt-1.5 text-xs text-rose-400">
              ⚠ {stats.reconcile_alerts} 个资源上游少报（对账告警）
            </div>
          )}
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-sm">
            <span>待结算冻结 / 可提现 ({currency})</span>
            <Wallet className="w-4 h-4 text-amber-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-amber-300">
            {formatMoney(Number(accounts?.pending ?? 0), currency)}{' '}
            <span className="text-sm font-normal text-emerald-400">
              / {formatMoney(Number(accounts?.available ?? 0), currency)}
            </span>
          </div>
          <div className="mt-1 text-xs text-slate-500">离线权威账单对账解冻后即可提现</div>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="flex items-center justify-between text-slate-400 text-sm">
            <span>{user.role === 'admin' ? `平台累计毛利 (${currency})` : '我的推广邀请码'}</span>
            <TrendingUp className="w-4 h-4 text-indigo-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-indigo-400">
            {user.role === 'admin'
              ? formatMoney(Number(stats?.platform_profit ?? 0), currency)
              : user.invite_code}
          </div>
          <div className="mt-1 text-xs text-slate-500">
            {user.role === 'admin' ? `平台总用户: ${stats?.total_users ?? 0} · 参考汇率 6.72` : '邀请下级注册自动绑定利润树'}
          </div>
        </div>
      </div>

      {/* My Effective Pricing Catalog */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <div className="flex items-center justify-between mb-4">
          <div>
            <h3 className="text-base font-semibold text-white">全品类收货价目表（兼容折扣制 & 元/刀口径）</h3>
            <p className="text-xs text-slate-400 mt-0.5">
              官Key/云IAM 对齐 lk999 折扣制（官方价 × 折扣%）；订阅/RT/SK 对齐 G1/004 元每刀口径（参考汇率 6.72）
            </p>
          </div>
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
          {pricing.map((p) => (
            <div key={p.resource_type} className="bg-slate-950/70 border border-slate-800 rounded-lg p-3.5">
              <div className="flex items-center justify-between">
                <span className="text-[11px] px-1.5 py-0.5 rounded bg-slate-800 text-slate-300">
                  {CATEGORY_LABELS[p.category] || p.category}
                </span>
                {p.pricing_mode === 'discount' ? (
                  <span className="text-[11px] font-mono text-emerald-400">折扣 {p.discount_pct}%</span>
                ) : (
                  <span className="text-[11px] font-mono text-amber-300">汇率 {p.exchange_rate}</span>
                )}
              </div>
              <div className="text-sm font-medium text-white mt-2">{p.display_name}</div>
              <div className="mt-1.5 text-lg font-bold text-cyan-400">
                {formatMoney(p.my_buy_price, currency, 3)}
                <span className="text-xs font-normal text-slate-500"> / 消耗$1</span>
              </div>
            </div>
          ))}
        </div>
      </div>

      {/* Live Upstream RFQ Comparison Board */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <div className="flex flex-wrap items-center justify-between gap-3 mb-4">
          <div>
            <h3 className="text-base font-semibold text-white">多上游实时询价与跨口径比价看板</h3>
            <p className="text-xs text-slate-400 mt-0.5">
              自动将各上游「折扣% × 汇率」与「元/刀」统一折算为等效单价，按【价格 55% + 信用 25% + 缺口 15% - 敞口 20%】路由
            </p>
          </div>
          <div className="flex gap-2">
            <button
              onClick={onRefreshQuotes}
              disabled={busy}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs font-medium text-cyan-300 border border-slate-700 disabled:opacity-50"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${busy ? 'animate-spin' : ''}`} />
              立即全网询价
            </button>
            <button
              onClick={onPollUsage}
              disabled={busy}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-xs font-medium text-white disabled:opacity-50"
            >
              <Activity className="w-3.5 h-3.5" />
              立即轮询上游账单
            </button>
          </div>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left">
            <thead className="text-xs text-slate-400 border-b border-slate-800">
              <tr>
                <th className="py-2.5 pr-4">资源类型</th>
                <th className="py-2.5 pr-4">上游台子</th>
                <th className="py-2.5 pr-4">上游原始口径</th>
                <th className="py-2.5 pr-4">折算等效单价 ({currency}/$1)</th>
                <th className="py-2.5 pr-4">空位 / 需求缺口</th>
                <th className="py-2.5">刷新时间</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70">
              {quotes.map((q) => (
                <tr key={q.id} className="hover:bg-slate-800/30">
                  <td className="py-2.5 pr-4 font-medium text-slate-200">
                    {RES_TYPE_LABELS[q.resource_type] || q.resource_type}
                  </td>
                  <td className="py-2.5 pr-4 text-slate-300">{q.upstream_name}</td>
                  <td className="py-2.5 pr-4 text-xs font-mono text-slate-400">
                    {q.pricing_mode === 'discount'
                      ? `${q.discount_pct.toFixed(1)}% 折扣 (FX ${q.exchange_rate})`
                      : `¥${q.buy_price.toFixed(3)}/刀 (FX ${q.exchange_rate})`}
                  </td>
                  <td className="py-2.5 pr-4 font-semibold text-emerald-400 font-mono">
                    {formatMoney(q.buy_price, currency, 3)}
                  </td>
                  <td className="py-2.5 pr-4 text-slate-300">
                    {q.filled_quota} / {q.demand_quota}{' '}
                    <span className="text-xs text-cyan-400">(余 {Math.max(0, q.demand_quota - q.filled_quota)})</span>
                  </td>
                  <td className="py-2.5 text-xs text-slate-500">{new Date(q.updated_at).toLocaleTimeString()}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  )
}
