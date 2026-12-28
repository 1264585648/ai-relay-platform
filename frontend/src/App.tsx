import React, { useEffect, useState } from 'react'
import {
  LayoutDashboard,
  KeyRound,
  Users,
  Server,
  Wallet,
  Globe,
  LogOut,
  Zap,
  AlertCircle,
  CheckCircle2,
  Sun,
  Moon,
} from 'lucide-react'
import {
  Accounts,
  apiFetch,
  MyPriceRow,
  Resource,
  Upstream,
  UpstreamQuote,
  User,
} from './api/client'
import { OverviewPanel } from './components/OverviewPanel'
import { SupplierOverview } from './components/SupplierOverview'
import { ResourcePanel } from './components/ResourcePanel'
import { ProxyPanel } from './components/ProxyPanel'
import { AgentPanel } from './components/AgentPanel'
import { UpstreamPanel } from './components/UpstreamPanel'
import { FinancePanel } from './components/FinancePanel'

type Tab = 'overview' | 'resources' | 'proxies' | 'agent' | 'upstreams' | 'finance'

export default function App() {
  const [token, setToken] = useState<string | null>(() => localStorage.getItem('relay_token'))
  const [user, setUser] = useState<User | null>(null)
  const [accounts, setAccounts] = useState<Accounts>({ pending: 0, available: 0, withdrawing: 0 })
  const [pricing, setPricing] = useState<MyPriceRow[]>([])
  const [stats, setStats] = useState<any>(null)
  const [upstreams, setUpstreams] = useState<Upstream[]>([])
  const [quotes, setQuotes] = useState<UpstreamQuote[]>([])
  const [resources, setResources] = useState<Resource[]>([])
  const [tab, setTab] = useState<Tab>('overview')
  const [isDark, setIsDark] = useState(() => localStorage.getItem('relay_theme') === 'dark')

  useEffect(() => {
    document.documentElement.classList.toggle('dark', isDark)
    localStorage.setItem('relay_theme', isDark ? 'dark' : 'light')
  }, [isDark])
  const [presetType, setPresetType] = useState<{ type: string; nonce: number } | null>(null)
  const [currency, setCurrency] = useState<'CNY' | 'USD'>('CNY')
  const [busy, setBusy] = useState(false)
  const [toast, setToast] = useState<{ msg: string; isErr?: boolean } | null>(null)

  const [authMode, setAuthMode] = useState<'login' | 'register'>('login')
  const [username, setUsername] = useState('supplier_demo')
  const [password, setPassword] = useState('user123')
  const [inviteCode, setInviteCode] = useState('AGENT888')
  const [regRole, setRegRole] = useState<'supplier' | 'agent'>('supplier')

  const notify = (msg: string, isErr = false) => {
    setToast({ msg, isErr })
    setTimeout(() => setToast(null), 4000)
  }

  const loadAll = async () => {
    try {
      const [meRes, statRes, resList] = await Promise.all([
        apiFetch('/api/me'),
        apiFetch('/api/dashboard/stats'),
        apiFetch('/api/resources'),
      ])
      setUser(meRes.user)
      setAccounts(meRes.accounts)
      setPricing(meRes.pricing || [])
      setStats(statRes)
      setResources(resList.resources || [])
      // Upstream identities and prices are admin-only.
      if (meRes.user?.role === 'admin') {
        const upRes = await apiFetch('/api/upstreams')
        setUpstreams(upRes.upstreams || [])
        setQuotes(upRes.quotes || [])
      } else {
        setUpstreams([])
        setQuotes([])
      }
    } catch (err: any) {
      if (err.message.includes('登录') || err.message.includes('Token')) {
        logout()
      } else {
        notify(err.message, true)
      }
    }
  }

  useEffect(() => {
    if (token) {
      loadAll()
    }
  }, [token])

  const handleAuth = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      const path = authMode === 'login' ? '/api/auth/login' : '/api/auth/register'
      const body =
        authMode === 'login'
          ? { username, password }
          : { username, password, invite_code: inviteCode, role: regRole }
      const res = await apiFetch(path, { method: 'POST', body: JSON.stringify(body) })
      localStorage.setItem('relay_token', res.token)
      setToken(res.token)
      notify(authMode === 'login' ? `欢迎回来，${res.user.username}` : '注册成功！已自动登录')
    } catch (err: any) {
      notify(err.message, true)
    } finally {
      setBusy(false)
    }
  }

  const quickLogin = (u: string, p: string) => {
    setAuthMode('login')
    setUsername(u)
    setPassword(p)
  }

  const logout = () => {
    localStorage.removeItem('relay_token')
    setToken(null)
    setUser(null)
  }

  const refreshQuotes = async () => {
    setBusy(true)
    try {
      const res = await apiFetch('/api/upstreams/refresh-quotes', { method: 'POST' })
      notify(`全网询价完成，已更新 ${res.updated_quotes} 条上游报价`)
      await loadAll()
    } catch (err: any) {
      notify(err.message, true)
    } finally {
      setBusy(false)
    }
  }

  const pollUsage = async () => {
    setBusy(true)
    try {
      const res = await apiFetch('/api/upstreams/poll-usage', { method: 'POST' })
      notify(`上游账单轮询完成！本次结算 ${res.polled_resources} 个活跃资源的增量消耗`)
      await loadAll()
    } catch (err: any) {
      notify(err.message, true)
    } finally {
      setBusy(false)
    }
  }

  if (!token || !user) {
    return (
      <div className="min-h-screen bg-slate-950 flex items-center justify-center p-4">
        <div className="w-full max-w-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-2xl p-6 shadow-xl space-y-5 transition-colors">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-3">
              <div className="w-10 h-10 rounded-xl bg-gradient-to-br from-cyan-500 to-indigo-600 flex items-center justify-center">
                <Zap className="w-5 h-5 text-white" />
              </div>
              <div>
                <h1 className="text-lg font-bold text-slate-900 dark:text-white">AI Relay Hub v2.0</h1>
                <p className="text-xs text-slate-500 dark:text-slate-400">全品类官Key / 云IAM / 订阅RT 收单中转与结算平台</p>
              </div>
            </div>
            <button
              onClick={() => setIsDark(!isDark)}
              className="p-2 rounded-full hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500 dark:text-slate-400"
            >
              {isDark ? <Sun className="w-5 h-5" /> : <Moon className="w-5 h-5" />}
            </button>
          </div>

          {toast && (
            <div
              className={`p-3 rounded-lg text-xs flex items-center gap-2 ${
                toast.isErr
                  ? 'bg-rose-500/15 text-rose-300 border border-rose-500/30'
                  : 'bg-emerald-500/15 text-emerald-300 border border-emerald-500/30'
              }`}
            >
              {toast.isErr ? <AlertCircle className="w-4 h-4" /> : <CheckCircle2 className="w-4 h-4" />}
              {toast.msg}
            </div>
          )}

          <div className="flex rounded-full bg-slate-100 dark:bg-slate-950 p-1 border border-slate-200 dark:border-slate-800">
            <button
              onClick={() => setAuthMode('login')}
              className={`flex-1 py-1.5 text-xs font-medium rounded-full transition-all ${
                authMode === 'login' ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-sm' : 'text-slate-500 hover:text-slate-700 dark:text-slate-400'
              }`}
            >
              账号登录
            </button>
            <button
              onClick={() => setAuthMode('register')}
              className={`flex-1 py-1.5 text-xs font-medium rounded-full transition-all ${
                authMode === 'register' ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-sm' : 'text-slate-500 hover:text-slate-700 dark:text-slate-400'
              }`}
            >
              注册 / 邀请入驻
            </button>
          </div>

          <form onSubmit={handleAuth} className="space-y-3">
            <div>
              <label className="block text-xs text-slate-500 dark:text-slate-400 mb-1">用户名</label>
              <input
                required
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-700 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-white focus:ring-2 focus:ring-cyan-500/20 outline-none"
              />
            </div>
            <div>
              <label className="block text-xs text-slate-500 dark:text-slate-400 mb-1">密码</label>
              <input
                type="password"
                required
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-700 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-white focus:ring-2 focus:ring-cyan-500/20 outline-none"
              />
            </div>
            {authMode === 'register' && (
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs text-slate-500 dark:text-slate-400 mb-1">入驻角色</label>
                  <select
                    value={regRole}
                    onChange={(e) => setRegRole(e.target.value as any)}
                    className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-700 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-white"
                  >
                    <option value="supplier">供货商</option>
                    <option value="agent">代理商</option>
                  </select>
                </div>
                <div>
                  <label className="block text-xs text-slate-500 dark:text-slate-400 mb-1">邀请码</label>
                  <input
                    value={inviteCode}
                    onChange={(e) => setInviteCode(e.target.value)}
                    placeholder="如 AGENT888"
                    className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-700 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-white font-mono"
                  />
                </div>
              </div>
            )}
            <button
              type="submit"
              disabled={busy}
              className="w-full py-2.5 rounded-xl bg-slate-900 dark:bg-white text-white dark:text-slate-900 text-sm font-semibold hover:bg-slate-800 dark:hover:bg-slate-200 transition-colors"
            >
              {authMode === 'login' ? '立即登录' : '注册并进入工作台'}
            </button>
          </form>

          <div className="border-t border-slate-100 dark:border-slate-800 pt-4">
            <div className="text-xs text-slate-500 dark:text-slate-400 mb-2">演示体验账号：</div>
            <div className="grid grid-cols-3 gap-2 text-xs">
              <button
                onClick={() => quickLogin('supplier_demo', 'user123')}
                className="p-2 rounded-xl bg-slate-50 dark:bg-slate-950 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition-colors"
              >
                <div className="font-medium text-emerald-600 dark:text-emerald-400">供货商</div>
                <div className="text-[11px] text-slate-400">supplier_demo</div>
              </button>
              <button
                onClick={() => quickLogin('agent_alpha', 'agent123')}
                className="p-2 rounded-xl bg-slate-50 dark:bg-slate-950 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition-colors"
              >
                <div className="font-medium text-indigo-600 dark:text-indigo-400">代理商</div>
                <div className="text-[11px] text-slate-400">agent_alpha</div>
              </button>
              <button
                onClick={() => quickLogin('admin', 'admin123')}
                className="p-2 rounded-xl bg-slate-50 dark:bg-slate-950 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition-colors"
              >
                <div className="font-medium text-amber-600 dark:text-amber-400">管理</div>
                <div className="text-[11px] text-slate-400">admin</div>
              </button>
            </div>
          </div>
        </div>
      </div>
    )
  }

  const allNavItems: { id: Tab; label: string; icon: any }[] = [
    { id: 'overview', label: user.role === 'admin' ? '总览与比价' : '总览', icon: LayoutDashboard },
    { id: 'resources', label: '批量上号', icon: KeyRound },
    { id: 'proxies', label: '代理 IP 池', icon: Globe },
    { id: 'agent', label: '代理与团队', icon: Users },
    { id: 'upstreams', label: '上游台子', icon: Server },
    { id: 'finance', label: '账本与结算', icon: Wallet },
  ]
  const navItems = allNavItems.filter((item) => item.id !== 'upstreams' || user.role === 'admin')

  const isAdmin = user.role === 'admin'
  const goSubmit = (resourceType?: string) => {
    setPresetType(resourceType ? { type: resourceType, nonce: Date.now() } : null)
    setTab('resources')
  }

  return (
    <div className="min-h-screen bg-[#F7F8FA] text-slate-900 dark:bg-[#0B0F14] dark:text-slate-100 flex flex-col transition-colors">
      <header className="sticky top-0 z-20 bg-white/80 dark:bg-[#0B0F14]/80 backdrop-blur border-b border-slate-200 dark:border-slate-800 transition-colors">
        <div className="max-w-7xl mx-auto px-4 h-16 flex items-center justify-between gap-4">
          <div className="flex items-center gap-5">
            <div className="flex items-center gap-2 font-bold text-slate-900 dark:text-white">
              <Zap className="w-5 h-5 text-emerald-600 dark:text-emerald-400" />
              <span>AI Relay Hub</span>
            </div>
            <nav className="hidden md:flex items-center gap-1 p-1 bg-slate-100 dark:bg-slate-950 rounded-full border border-slate-200 dark:border-slate-800">
              {navItems.map((item) => {
                const Icon = item.icon
                return (
                  <button
                    key={item.id}
                    onClick={() => setTab(item.id)}
                    className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-full text-xs font-medium transition-all ${
                      tab === item.id
                        ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-sm'
                        : 'text-slate-500 hover:text-slate-900 dark:hover:text-white'
                    }`}
                  >
                    <Icon className="w-3.5 h-3.5" />
                    {item.label}
                  </button>
                )
              })}
            </nav>
          </div>

          <div className="flex items-center gap-3">
            <button
              onClick={() => setIsDark(!isDark)}
              className="p-2 rounded-full hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500 dark:text-slate-400"
            >
              {isDark ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
            </button>
            <div className="flex rounded-full bg-slate-100 dark:bg-slate-950 p-0.5 border border-slate-200 dark:border-slate-800 text-xs">
              <button
                onClick={() => setCurrency('CNY')}
                className={`px-3 py-1 rounded-full ${currency === 'CNY' ? 'bg-white dark:bg-slate-800 text-emerald-600 dark:text-emerald-400 shadow-sm font-medium' : 'text-slate-500'}`}
              >
                ¥ CNY
              </button>
              <button
                onClick={() => setCurrency('USD')}
                className={`px-3 py-1 rounded-full ${currency === 'USD' ? 'bg-white dark:bg-slate-800 text-emerald-600 dark:text-emerald-400 shadow-sm font-medium' : 'text-slate-500'}`}
              >
                $ USD
              </button>
            </div>

            <div className="text-right">
              <div className="text-xs font-semibold text-slate-900 dark:text-white">{user.username}</div>
              <div className="text-[11px] uppercase text-emerald-600 dark:text-emerald-400">{user.role}</div>
            </div>
            <button
              onClick={logout}
              className="p-2 rounded-full bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 transition-colors"
              title="退出登录"
            >
              <LogOut className="w-4 h-4" />
            </button>
          </div>
        </div>
      </header>

      {toast && (
        <div className="fixed bottom-5 right-5 z-50 max-w-md">
          <div
            className={`px-4 py-3 rounded-xl shadow-xl border text-xs flex items-center gap-2 ${
              toast.isErr
                ? 'bg-rose-950/95 border-rose-500/40 text-rose-200'
                : 'bg-emerald-950/95 border-emerald-500/40 text-emerald-200'
            }`}
          >
            {toast.isErr ? <AlertCircle className="w-4 h-4 shrink-0" /> : <CheckCircle2 className="w-4 h-4 shrink-0" />}
            <span>{toast.msg}</span>
          </div>
        </div>
      )}

      <main className="max-w-7xl w-full mx-auto px-4 py-6 flex-1">
        {tab === 'overview' && !isAdmin && (
          <SupplierOverview currency={currency} onGoSubmit={goSubmit} onGoFinance={() => setTab('finance')} notify={notify} />
        )}
        {tab === 'overview' && isAdmin && (
          <OverviewPanel
            user={user}
            stats={stats}
            accounts={accounts}
            pricing={pricing}
            quotes={quotes}
            currency={currency}
            onRefreshQuotes={refreshQuotes}
            onPollUsage={pollUsage}
            busy={busy}
          />
        )}
        {tab === 'resources' && (
          <ResourcePanel
            resources={resources}
            currency={currency}
            isAdmin={isAdmin}
            presetType={presetType}
            onChanged={loadAll}
            onPollUsage={pollUsage}
            notify={notify}
          />
        )}
        {tab === 'proxies' && <ProxyPanel isAdmin={user.role === 'admin'} notify={notify} />}
        {tab === 'agent' && <AgentPanel user={user} notify={notify} />}
        {tab === 'upstreams' && isAdmin && (
          <UpstreamPanel
            upstreams={upstreams}
            isAdmin={user.role === 'admin'}
            onChanged={loadAll}
            onRefreshQuotes={refreshQuotes}
            notify={notify}
          />
        )}
        {tab === 'finance' && <FinancePanel user={user} notify={notify} onChanged={loadAll} />}
      </main>
    </div>
  )
}
