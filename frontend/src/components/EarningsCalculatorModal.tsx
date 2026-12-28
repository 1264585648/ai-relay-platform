import React, { useEffect, useState } from 'react'
import { X, Calculator, Copy, Check } from 'lucide-react'

export interface CalcMarketItem {
  resource_type: string
  display_name: string
  my_price: number
}

interface Props {
  open: boolean
  onClose: () => void
  market: CalcMarketItem[]
  defaultFx: number
  initialType?: string
}

const USD_PRESETS = [100, 500, 1000, 5000, 10000]
const FX_PRESETS = [
  { val: 6.67, label: '6.67 优' },
  { val: 6.7, label: '6.70' },
  { val: 6.72, label: '6.72 标准' },
  { val: 6.8, label: '6.80 偏高' },
]

export const EarningsCalculatorModal: React.FC<Props> = ({
  open,
  onClose,
  market,
  defaultFx,
  initialType,
}) => {
  const [selectedType, setSelectedType] = useState<string>('')
  const [unitPrice, setUnitPrice] = useState<number>(5.1)
  const [usdAmount, setUsdAmount] = useState<number>(1000)
  const [fxRate, setFxRate] = useState<number>(defaultFx || 6.72)
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    if (!open) return
    setFxRate(defaultFx || 6.72)
    const target =
      (initialType && market.find((m) => m.resource_type === initialType)) ||
      market[0]
    if (target) {
      setSelectedType(target.resource_type)
      setUnitPrice(target.my_price)
    }
  }, [open, initialType, market, defaultFx])

  if (!open) return null

  const currentItem = market.find((m) => m.resource_type === selectedType)
  const totalCNY = Math.max(0, usdAmount) * Math.max(0, unitPrice)
  const safeFx = fxRate > 0 ? fxRate : 6.72
  const totalUSDT = totalCNY / safeFx
  const usdtPerUsd = unitPrice / safeFx

  const formulaText = `${currentItem?.display_name || '自定义资源'}: $${usdAmount.toLocaleString()} × ¥${unitPrice.toFixed(
    3,
  )}/刀 = ¥${totalCNY.toFixed(2)} ≈ ${totalUSDT.toFixed(2)} USDT (÷${safeFx.toFixed(2)}, 实得 ${usdtPerUsd.toFixed(3)} U/刀)`

  const handleCopy = () => {
    navigator.clipboard.writeText(formulaText)
    setCopied(true)
    setTimeout(() => setCopied(false), 1800)
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/55 backdrop-blur-sm p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-lg rounded-2xl bg-white dark:bg-[#111827] border border-slate-200 dark:border-slate-800 shadow-2xl overflow-hidden text-slate-900 dark:text-slate-100"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center justify-between px-5 py-4 border-b border-slate-200 dark:border-slate-800">
          <div className="flex items-center gap-2 font-semibold text-base text-slate-900 dark:text-white">
            <Calculator className="w-4 h-4 text-emerald-600 dark:text-emerald-400" />
            <span>收益结算计算器</span>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-full text-slate-500 hover:text-slate-900 dark:text-slate-400 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Body */}
        <div className="p-5 space-y-4">
          {/* Resource Selector */}
          <div>
            <label className="block text-xs font-medium text-slate-600 dark:text-slate-400 mb-1.5">
              引入在收行情
            </label>
            <select
              value={selectedType}
              onChange={(e) => {
                const rt = e.target.value
                setSelectedType(rt)
                const found = market.find((m) => m.resource_type === rt)
                if (found) setUnitPrice(found.my_price)
              }}
              className="w-full rounded-xl bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 px-3 py-2 text-sm text-slate-900 dark:text-white focus:outline-none focus:ring-2 focus:ring-emerald-500/40"
            >
              {market.map((m) => (
                <option key={m.resource_type} value={m.resource_type}>
                  {m.display_name}（¥{m.my_price.toFixed(3)} / 刀）
                </option>
              ))}
            </select>
          </div>

          {/* Unit Price + USD Amount */}
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-medium text-slate-600 dark:text-slate-400 mb-1.5">
                到手单价 (¥ / $1)
              </label>
              <input
                type="number"
                step="0.01"
                min="0"
                value={unitPrice}
                onChange={(e) => setUnitPrice(Number(e.target.value) || 0)}
                className="w-full rounded-xl bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 px-3 py-2 text-sm font-mono tabular-nums text-slate-900 dark:text-white"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-600 dark:text-slate-400 mb-1.5">
                预计跑量额度 ($ USD)
              </label>
              <input
                type="number"
                step="10"
                min="0"
                value={usdAmount}
                onChange={(e) => setUsdAmount(Number(e.target.value) || 0)}
                className="w-full rounded-xl bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 px-3 py-2 text-sm font-mono tabular-nums text-slate-900 dark:text-white"
              />
            </div>
          </div>

          {/* USD Quick Presets */}
          <div className="flex flex-wrap gap-1.5">
            {USD_PRESETS.map((v) => (
              <button
                key={v}
                type="button"
                onClick={() => setUsdAmount(v)}
                className={`px-3 py-1 rounded-full text-xs font-mono tabular-nums transition ${
                  usdAmount === v
                    ? 'bg-slate-900 text-white dark:bg-emerald-500 dark:text-slate-950 font-semibold'
                    : 'bg-slate-100 text-slate-700 hover:bg-slate-200 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700'
                }`}
              >
                ${v.toLocaleString()}
              </button>
            ))}
          </div>

          {/* FX Rate Presets */}
          <div>
            <div className="flex items-center justify-between mb-1.5">
              <label className="text-xs font-medium text-slate-600 dark:text-slate-400">
                结算汇率 (RMB ÷ USDT)
              </label>
              <input
                type="number"
                step="0.01"
                value={fxRate}
                onChange={(e) => setFxRate(Number(e.target.value) || 6.72)}
                className="w-20 text-right rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 px-2 py-0.5 text-xs font-mono tabular-nums text-slate-900 dark:text-white"
              />
            </div>
            <div className="flex flex-wrap gap-1.5">
              {FX_PRESETS.map((p) => (
                <button
                  key={p.val}
                  type="button"
                  onClick={() => setFxRate(p.val)}
                  className={`px-3 py-1 rounded-full text-xs font-mono tabular-nums transition ${
                    Math.abs(fxRate - p.val) < 0.001
                      ? 'bg-slate-900 text-white dark:bg-emerald-500 dark:text-slate-950 font-semibold'
                      : 'bg-slate-100 text-slate-700 hover:bg-slate-200 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700'
                  }`}
                >
                  {p.label}
                </button>
              ))}
            </div>
          </div>

          {/* 3 Summary Cards */}
          <div className="grid grid-cols-3 gap-3 pt-1">
            <div className="rounded-xl bg-slate-50 dark:bg-slate-900/80 border border-slate-200 dark:border-slate-800 p-3">
              <div className="text-[11px] text-slate-500 dark:text-slate-400">总消耗额度</div>
              <div className="mt-1 text-base font-bold font-mono tabular-nums text-slate-900 dark:text-white">
                ${usdAmount.toLocaleString()}
              </div>
            </div>
            <div className="rounded-xl bg-amber-50/70 dark:bg-amber-500/10 border border-amber-200/80 dark:border-amber-500/20 p-3">
              <div className="text-[11px] text-amber-700 dark:text-amber-300">应结人民币</div>
              <div className="mt-1 text-base font-bold font-mono tabular-nums text-amber-700 dark:text-amber-300">
                ¥{totalCNY.toFixed(2)}
              </div>
            </div>
            <div className="rounded-xl bg-emerald-50 dark:bg-emerald-500/10 border border-emerald-200 dark:border-emerald-500/25 p-3">
              <div className="text-[11px] text-emerald-700 dark:text-emerald-300">折合到手 USDT</div>
              <div className="mt-1 text-base font-bold font-mono tabular-nums text-emerald-700 dark:text-emerald-400">
                {totalUSDT.toFixed(2)} U
              </div>
            </div>
          </div>

          {/* Formula Preview */}
          <div className="rounded-xl bg-slate-100/80 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 px-3 py-2 text-[11px] font-mono text-slate-600 dark:text-slate-400 break-all">
            {formulaText}
          </div>
        </div>

        {/* Footer */}
        <div className="flex items-center justify-end gap-2 px-5 py-3.5 border-t border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-slate-950/40">
          <button
            type="button"
            onClick={onClose}
            className="px-4 py-2 rounded-full text-xs font-medium text-slate-600 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800"
          >
            关闭
          </button>
          <button
            type="button"
            onClick={handleCopy}
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-full bg-slate-900 hover:bg-slate-800 dark:bg-emerald-500 dark:hover:bg-emerald-400 text-white dark:text-slate-950 text-xs font-semibold"
          >
            {copied ? <Check className="w-3.5 h-3.5" /> : <Copy className="w-3.5 h-3.5" />}
            {copied ? '已复制公式' : '复制计算公式'}
          </button>
        </div>
      </div>
    </div>
  )
}
