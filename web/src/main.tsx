// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { lazy, StrictMode, Suspense, useEffect } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClientProvider, useMutation } from '@tanstack/react-query'
import { createRootRoute, createRoute, createRouter, lazyRouteComponent, Link, Outlet, RouterProvider, useRouterState } from '@tanstack/react-router'
import { Bell, BookOpen, FlaskConical, Headset, Layers3, LayoutGrid, LogOut, MessagesSquare, ReceiptText, ShieldCheck } from 'lucide-react'
import '@fontsource-variable/inter'
import './style.css'
import { operations, query, setSession, useSession, useSetup, useSite, useUnreadCount, type User } from './api/client'
import { PlansPage, GuidePage } from './plans'
import { Button, Failure, Legal, Loader, SiteLogo } from './ui'
import { hide, show, useOverlay } from './overlay'
import { ThemePicker } from './theme'

const Account = lazyRouteComponent(() => import('./account'), 'Account')
const Dialogs = lazy(() => import('./dialogs').then(m => ({default: m.Dialogs})))
const Setup = lazy(() => import('./setup'))

function Startup() {
  const {data, error, isPending, isFetching, refetch} = useSetup()
  if (isPending) return <Loader/>
  if (error) return <main className="container-wrap empty">
    <h1>无法读取安装状态</h1><Failure error={error} retry={() => void refetch()}/>
  </main>
  if (!data.initialized) return <Suspense fallback={<Loader/>}>
    <Setup status={data} retry={() => void refetch()} checking={isFetching}/>
  </Suspense>
  return <Layout/>
}

function NotificationLink({user}: {user: User}) {
  const {data, error} = useUnreadCount(user)
  const count = data?.unreadCount ?? 0
  const title = error ? '站内通知，未读数暂不可用' : count ? '站内通知，' + count + ' 条未读' : '站内通知'
  return <Link to="/notifications" className="notification-link" title={title} aria-label={title}>
    <Bell size={18} aria-hidden/><span>站内通知</span>
    {count > 0 && <strong>{count > 99 ? '99+' : count}</strong>}
  </Link>
}

function Header({workspace}: {workspace: boolean}) {
  const {data: user, isPending} = useSession()
  const {data: site, error, refetch} = useSite()
  const name = site?.siteName || 'SubKite'
  useEffect(() => {
    document.title = name + ' 订阅中心'
  }, [name])
  const logout = useMutation({
    mutationFn: operations.logout,
    onSuccess: () => { hide(); return setSession(null) },
  })
  return <header className="site-header">
    <div className="container-wrap topbar">
      <Link to="/" className="logo" aria-label={name + ' 订阅中心'} title={name}>
        <SiteLogo url={site?.logoUrl}/><span>{name}</span>
      </Link>
      <nav aria-label="主导航">
        <Link to="/" activeOptions={{exact: true}}><LayoutGrid/>选购套餐</Link>
        <Link to="/subscriptions"><Layers3/>我的订阅</Link>
        <Link to="/orders"><ReceiptText/>订单记录</Link>
        <Link to="/guide"><BookOpen/>使用指南</Link>
        {user?.role === 'admin' && <Link to="/admin"><ShieldCheck/>运营管理</Link>}
        {user?.role === 'support' && <Link to="/admin"><Headset/>客服工作台</Link>}
      </nav>
      <div className="session">
        {user && <Link to="/tickets" className="notification-link ticket-link" title="我的工单" aria-label="我的工单">
          <MessagesSquare size={18} aria-hidden/><span>我的工单</span>
        </Link>}
        {user && <NotificationLink user={user}/>}
        <div className="session-controls">
          <ThemePicker placement={workspace ? 'sidebar' : 'header'}/>
          {user ? <>
            <Link to="/security" className="account-shortcut" title="账户安全" aria-label="账户安全">
              <span className="avatar">{user.email.slice(0,1).toUpperCase()}<ShieldCheck size={14} aria-hidden/></span>
              <span className="account-identity">
                <span className="account-name" title={user.email}>{user.email}</span>
                <span className="account-caption">账户安全</span>
              </span>
            </Link>
            <button className="logout" title="退出登录" aria-label="退出登录" disabled={logout.isPending} onClick={() => logout.mutate()}><LogOut size={16}/></button>
          </> : !isPending && <>
            <Button variant="plain" onClick={() => show({view: 'auth', mode: 'login'})}>登录</Button>
            {site?.registrationEnabled && <Button onClick={() => show({view: 'auth', mode: 'register'})}>注册</Button>}
          </>}
        </div>
      </div>
    </div>
    {error && <div className="logout-error"><Failure error={error} retry={refetch}/></div>}
    {logout.error && <div className="logout-error"><Failure error={logout.error}/></div>}
  </header>
}

function Layout() {
  const {data: user} = useSession()
  const path = useRouterState({select: state => state.location.pathname})
  const workspace = !!user && ['/subscriptions', '/orders', '/admin', '/notifications', '/security', '/tickets'].includes(path.replace(/\/$/, ''))
  const hasOverlay = useOverlay(s => s.overlay !== null)
  return <div className={workspace ? 'shell workspace' : 'shell'}>
    <Header workspace={workspace}/>
    <div className="page">
      <main className="container-wrap main-content">
        <Suspense fallback={<Loader/>}><Outlet/></Suspense>
      </main>
      <footer className="container-wrap site-footer">
        <Legal/>
        <span className="flex items-center gap-2"><FlaskConical size={14}/>本地演示 · 流量直连</span>
      </footer>
    </div>
    {hasOverlay && <Suspense fallback={<div className="modal-overlay" role="status" aria-label="正在加载"/>}><Dialogs user={user}/></Suspense>}
  </div>
}

const rootRoute = createRootRoute({
  component: Startup,
  notFoundComponent: () => <div className="empty">
    <h1>页面不存在</h1><Button asChild><Link to="/">返回套餐页</Link></Button>
  </div>,
})
const router = createRouter({
  routeTree: rootRoute.addChildren([
    createRoute({getParentRoute: () => rootRoute, path: '/', component: PlansPage}),
    createRoute({getParentRoute: () => rootRoute, path: '/subscriptions', component: () => <Account page="subscriptions"/>}),
    createRoute({getParentRoute: () => rootRoute, path: '/orders', component: () => <Account page="orders"/>}),
    createRoute({getParentRoute: () => rootRoute, path: '/tickets', component: () => <Account page="tickets"/>}),
    createRoute({getParentRoute: () => rootRoute, path: '/notifications', component: () => <Account page="notifications"/>}),
    createRoute({getParentRoute: () => rootRoute, path: '/security', component: () => <Account page="security"/>}),
    createRoute({getParentRoute: () => rootRoute, path: '/admin', component: () => <Account page="admin"/>}),
    createRoute({getParentRoute: () => rootRoute, path: '/guide', component: GuidePage}),
  ]),
  scrollRestoration: true,
})

declare module '@tanstack/react-router' {
  interface Register { router: typeof router }
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={query}><RouterProvider router={router}/></QueryClientProvider>
  </StrictMode>
)
