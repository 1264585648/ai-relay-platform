import React, { useEffect, useState } from 'react'
import { Wallet, ArrowUpRight, CheckCircle2, XCircle, Unlock, ShieldAlert } from 'lucide-react'
import { apiFetch, LedgerEntry, UsageRecord, User, Withdrawal } from '../api/client'

interface Props {
  user: User
  notify: (msg: string, isErr?: boolean) => void
  onChanged: () => void
}

export const FinancePanel: React.FC<Props> = ({ user, notify, onChanged }) => {
  const [data, setData] = useState<any>(null)
  const [amount, setAmount] = useState('')
  const [channel, setChannel] = useState('usdt_trc20')
  const [address, setAddress] = useState('')

  const load = async () => {
    try {
      const res = await apiFetch('/api/finance/overview')
      setData(res)
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  useEffect(() => {
    load()
  }, [])

  const handleSettle = async (forceAll: boolean) => {
    try {
      const res = await apiFetch('/api/finance/settle', {
        method: 'POST',
        body: JSON.stringify({ force_all: forceAll }),
      })
      notify(`结算完成！共解冻 ${res.settled_accounts} 笔记录，释放可提现金额 ¥${Number(res.settled_amount).toFixed(2)}`)
      load()
      onChanged()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  const handleClawback = async (usage: UsageRecord) => {
    const reason = window.prompt(`对跑量记录 #${usage.id} 执行风控冲正扣款（原因）：`, '上游拒付/异常黑卡冲正')
    if (!reason) return
    try {
      await apiFetch('/api/finance/clawback', {
        method: 'POST',
        body: JSON.stringify({ usage_id: usage.id, amount: 0, reason }),
      })
      notify(`已对记录 #${usage.id} 执行全额风控冲正扣款`)
      load()
      onChanged()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  const handleWithdraw = async (e: React.FormEvent) => {
    e.preventDefault()
    try {
      await apiFetch('/api/finance/withdrawals', {
        method: 'POST',
        body: JSON.stringify({
          amount: Number(amount),
          channel,
          payout_address: address,
        }),
      })
      setAmount('')
      setAddress('')
      notify('提现申请已提交，对应余额已锁定至提现户')
      load()
      onChanged()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  const reviewWithdrawal = async (id: number, approve: boolean) => {
    try {
      await apiFetch(`/api/finance/withdrawals/${id}/review`, {
        method: 'POST',
        body: JSON.stringify({
          approve,
          tx_hash: approve ? `0xDEMO_TX_${Date.now()}` : '',
          remark: approve ? '运营审核通过已打款' : '信息核验未通过',
        }),
      })
      notify(approve ? '提现已审核打款' : '提现已驳回并退回余额')
      load()
      onChanged()
    } catch (err: any) {
      notify(err.message, true)
    }
  }

  const acc = data?.accounts || { pending: 0, available: 0, withdrawing: 0 }

  return (
    <div className="space-y-6">
      {/* 3-State Wallet Cards */}
      <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="text-xs text-slate-400">待确认冻结收益 (T+N Pending)</div>
          <div className="mt-2 text-2xl font-bold text-amber-300">¥{Number(acc.pending).toFixed(2)}</div>
          {user.role === 'admin' && (
            <div className="mt-3 flex flex-wrap gap-2">
              <button
                onClick={() => handleSettle(false)}
                className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700 text-xs"
              >
                <Unlock className="w-3.5 h-3.5" /> 到期自动解冻 (T+N)
              </button>
              <button
                onClick={() => handleSettle(true)}
                className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-amber-500/20 hover:bg-amber-500/30 text-amber-300 border border-amber-500/30 text-xs font-medium"
              >
                <Unlock className="w-3.5 h-3.5" /> 演示强制全额解冻
              </button>
            </div>
          )}
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="text-xs text-slate-400">可提现余额 (Available)</div>
          <div className="mt-2 text-2xl font-bold text-emerald-400">¥{Number(acc.available).toFixed(2)}</div>
          <div className="mt-2 text-xs text-slate-500">已对账确认，随时可申请提现</div>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
          <div className="text-xs text-slate-400">提现审核锁定中 (Withdrawing)</div>
          <div className="mt-2 text-2xl font-bold text-cyan-300">¥{Number(acc.withdrawing).toFixed(2)}</div>
          {user.role === 'admin' && (
            <div className="mt-2 text-xs text-indigo-400">
              平台累计净毛利: ¥{Number(data?.platform_profit || 0).toFixed(2)}
            </div>
          )}
        </div>
      </div>

      {/* Withdraw Form */}
      <form onSubmit={handleWithdraw} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-3">
        <h3 className="text-base font-semibold text-white flex items-center gap-2">
          <Wallet className="w-4 h-4 text-emerald-400" />
          申请提现
        </h3>
        <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
          <input
            type="number"
            step="0.01"
            required
            placeholder="提现金额 (最低 1.00 元)"
            value={amount}
            onChange={(e) => setAmount(e.target.value)}
            className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
          />
          <select
            value={channel}
            onChange={(e) => setChannel(e.target.value)}
            className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
          >
            <option value="usdt_trc20">USDT (TRC20)</option>
            <option value="usdt_erc20">USDT (ERC20)</option>
            <option value="binance_uid">Binance UID</option>
            <option value="alipay">支付宝</option>
          </select>
          <input
            type="text"
            required
            placeholder="收款钱包地址 / 账号"
            value={address}
            onChange={(e) => setAddress(e.target.value)}
            className="bg-slate-950 border border-slate-700 rounded-lg px-3 py-2 text-sm text-white"
          />
          <button
            type="submit"
            className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-sm font-medium text-white px-4 py-2"
          >
            <ArrowUpRight className="w-4 h-4" /> 提交提现申请
          </button>
        </div>
      </form>

      {/* Usage Records & Clawback */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <h3 className="text-base font-semibold text-white mb-3">跑量消费明细与风控冲正 (Usage Records)</h3>
        <div className="overflow-x-auto">
          <table className="w-full text-xs text-left">
            <thead className="text-slate-400 border-b border-slate-800">
              <tr>
                <th className="py-2 pr-3">ID / 资源</th>
                <th className="py-2 pr-3">增量消耗(USD)</th>
                <th className="py-2 pr-3">Token (入/出/缓存)</th>
                <th className="py-2 pr-3">{user.role === 'admin' ? '供货/代理/毛利 (CNY)' : '我的到手 (CNY)'}</th>
                <th className="py-2 pr-3">结算状态</th>
                <th className="py-2 text-right">风控操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/60">
              {(data?.usage_records || []).map((u: UsageRecord) => (
                <tr key={u.id}>
                  <td className="py-2 pr-3 font-mono text-slate-300">
                    #{u.id} · 资源#{u.resource_id}
                  </td>
                  <td className="py-2 pr-3 font-mono text-emerald-400">${u.delta_usd.toFixed(4)}</td>
                  <td className="py-2 pr-3 font-mono text-slate-400">
                    {u.input_tokens || u.output_tokens
                      ? `${u.input_tokens} / ${u.output_tokens} / ${u.cache_tokens}`
                      : '上游轮询'}
                  </td>
                  <td className="py-2 pr-3 font-mono text-slate-200">
                    {user.role === 'admin' ? (
                      <>
                        ¥{u.supplier_cny.toFixed(3)} / ¥{u.agent_commission.toFixed(3)} /{' '}
                        <span className="text-indigo-400">¥{u.platform_profit.toFixed(3)}</span>
                      </>
                    ) : (
                      <span className="text-emerald-400">¥{u.supplier_cny.toFixed(3)}</span>
                    )}
                  </td>
                  <td className="py-2 pr-3">
                    <span
                      className={`px-2 py-0.5 rounded-full ${
                        u.settlement_status === 'settled'
                          ? 'bg-emerald-500/15 text-emerald-400'
                          : u.settlement_status === 'clawed_back'
                          ? 'bg-rose-500/15 text-rose-400'
                          : 'bg-amber-500/15 text-amber-300'
                      }`}
                    >
                      {u.settlement_status}
                      {u.clawback_cny > 0 ? ` (-¥${u.clawback_cny.toFixed(2)})` : ''}
                    </span>
                  </td>
                  <td className="py-2 text-right">
                    {user.role === 'admin' && u.settlement_status !== 'clawed_back' && (
                      <button
                        onClick={() => handleClawback(u)}
                        className="inline-flex items-center gap-1 px-2 py-1 rounded bg-rose-600/20 hover:bg-rose-600/30 text-rose-300"
                      >
                        <ShieldAlert className="w-3 h-3" /> 冲正扣款
                      </button>
                    )}
                  </td>
                </tr>
              ))}
              {(data?.usage_records || []).length === 0 && (
                <tr>
                  <td colSpan={6} className="py-4 text-center text-slate-500">
                    暂无跑量记录
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Withdrawals Table */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <h3 className="text-base font-semibold text-white mb-3">提现记录与审核</h3>
        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left">
            <thead className="text-xs text-slate-400 border-b border-slate-800">
              <tr>
                <th className="py-2 pr-3">单号 / 用户</th>
                <th className="py-2 pr-3">金额</th>
                <th className="py-2 pr-3">渠道 / 收款地址</th>
                <th className="py-2 pr-3">状态</th>
                <th className="py-2 text-right">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70">
              {(data?.withdrawals || []).map((w: Withdrawal) => (
                <tr key={w.id}>
                  <td className="py-2.5 pr-3">
                    #{w.id} · <span className="text-slate-200">{w.username}</span>
                  </td>
                  <td className="py-2.5 pr-3 font-semibold text-amber-300">¥{w.amount.toFixed(2)}</td>
                  <td className="py-2.5 pr-3 text-xs text-slate-300">
                    {w.channel} · <span className="font-mono">{w.payout_address}</span>
                  </td>
                  <td className="py-2.5 pr-3 text-xs">
                    <span
                      className={`px-2 py-0.5 rounded-full ${
                        w.status === 'paid'
                          ? 'bg-emerald-500/15 text-emerald-400'
                          : w.status === 'rejected'
                          ? 'bg-rose-500/15 text-rose-400'
                          : 'bg-amber-500/15 text-amber-300'
                      }`}
                    >
                      {w.status}
                    </span>
                  </td>
                  <td className="py-2.5 text-right space-x-1.5">
                    {user.role === 'admin' && w.status === 'pending' && (
                      <>
                        <button
                          onClick={() => reviewWithdrawal(w.id, true)}
                          className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-emerald-600/20 text-emerald-300 text-xs"
                        >
                          <CheckCircle2 className="w-3.5 h-3.5" /> 通过打款
                        </button>
                        <button
                          onClick={() => reviewWithdrawal(w.id, false)}
                          className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-rose-600/20 text-rose-300 text-xs"
                        >
                          <XCircle className="w-3.5 h-3.5" /> 驳回
                        </button>
                      </>
                    )}
                  </td>
                </tr>
              ))}
              {(data?.withdrawals || []).length === 0 && (
                <tr>
                  <td colSpan={5} className="py-5 text-center text-slate-500">
                    暂无提现记录
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Immutable Ledger Entries */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5">
        <h3 className="text-base font-semibold text-white mb-3">不可变复式账本流水</h3>
        <div className="overflow-x-auto">
          <table className="w-full text-xs text-left">
            <thead className="text-slate-400 border-b border-slate-800">
              <tr>
                <th className="py-2 pr-3">时间</th>
                <th className="py-2 pr-3">账户类型</th>
                <th className="py-2 pr-3">业务类型</th>
                <th className="py-2 pr-3">变动金额</th>
                <th className="py-2 pr-3">变动后余额</th>
                <th className="py-2">说明</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/60">
              {(data?.ledger_entries || []).map((e: LedgerEntry) => (
                <tr key={e.id}>
                  <td className="py-2 pr-3 text-slate-500">{new Date(e.created_at).toLocaleTimeString()}</td>
                  <td className="py-2 pr-3 text-slate-300">{e.account_type}</td>
                  <td className="py-2 pr-3 font-mono text-cyan-300">{e.biz_type}</td>
                  <td
                    className={`py-2 pr-3 font-mono font-semibold ${
                      e.direction === 'credit' ? 'text-emerald-400' : 'text-rose-400'
                    }`}
                  >
                    {e.direction === 'credit' ? '+' : '-'}¥{e.amount.toFixed(4)}
                  </td>
                  <td className="py-2 pr-3 font-mono text-slate-300">¥{e.balance_after.toFixed(4)}</td>
                  <td className="py-2 text-slate-400">{e.remark}</td>
                </tr>
              ))}
              {(data?.ledger_entries || []).length === 0 && (
                <tr>
                  <td colSpan={6} className="py-5 text-center text-slate-500">
                    暂无账本流水，提交资源并触发一次消耗轮询后即可看到完整分账记录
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
