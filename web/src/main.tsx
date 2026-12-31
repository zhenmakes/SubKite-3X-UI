// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { lazy, StrictMode, Suspense, useEffect } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClientProvider } from '@tanstack/react-query'
import { createRootRoute, createRoute, createRouter, lazyRouteComponent, Link, Outlet, RouterProvider, useRouterState } from '@tanstack/react-router'
import { Bell, BookOpen, Layers3, LayoutGrid, MessagesSquare, ReceiptText } from 'lucide-react'
import '@fontsource-variable/inter'
import './style.css'
import './plans.css'
import { query, useSession, useSite, useUnreadCount, type User } from './api/client'
import { PlansPage, GuidePage } from './plans'
import { Button, Failure, Legal, Loader, SiteLogo } from './ui'
import { hide, show, useOverlay } from './overlay'
import { ThemePicker } from './theme'
import { SessionControls } from './session-controls'
import { allowedRole } from './entry'
import { checkoutReturn, gateways } from './checkout'

// Remove gateway parameters before the router or any API request uses this URL.
if (location.pathname === '/orders' && location.search) {
  const params = new URLSearchParams(location.search)
  if (gateways.some(gateway => params.has(gateway))) {
    history.replaceState(history.state, '', '/orders')
    const returned = checkoutReturn(params)
    if (returned) show({view: 'order', ...returned})
  }
}

const Account = lazyRouteComponent(() => import('./account'), 'Account')
const Dialogs = lazy(() => import('./dialogs').then(m => ({default: m.Dialogs})))

function Startup() {
  const {data, error, isPending, isFetching, refetch} = useSite()
  if (isPending) return <Loader/>
  if (error && !data) return <main className="container-wrap empty">
    <h1>无法读取站点信息</h1><Failure error={error} retry={() => void refetch()}/>
  </main>
  if (data?.initialized === false) return <main className="container-wrap empty text-center">
    <SiteLogo url={data.logoUrl}/>
    <h1>站点尚未初始化</h1>
    <p className="subtext">请联系管理员在管理后台完成初始化。</p>
    <Button variant="outline" loading={isFetching} onClick={() => void refetch()}>重新检查</Button>
    {error && <Failure error={error}/>}
  </main>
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
      </nav>
      <div className="session">
        {user && <Link to="/tickets" className="notification-link ticket-link" title="我的工单" aria-label="我的工单">
          <MessagesSquare size={18} aria-hidden/><span>我的工单</span>
        </Link>}
        {user && <NotificationLink user={user}/>}
        <div className="session-controls">
          <ThemePicker placement={workspace ? 'sidebar' : 'header'}/>
          {user ? <SessionControls user={user} onLogout={hide}/> : !isPending && <>
            <Button variant="plain" onClick={() => show({view: 'auth', mode: 'login'})}>登录</Button>
            {site?.registrationEnabled && <Button onClick={() => show({view: 'auth', mode: 'register'})}>注册</Button>}
          </>}
        </div>
      </div>
    </div>
    {error && <div className="logout-error"><Failure error={error} retry={refetch}/></div>}
  </header>
}

function Layout() {
  const {data: user, isPending} = useSession()
  const path = useRouterState({select: state => state.location.pathname})
  const workspace = !!user && ['/subscriptions', '/orders', '/notifications', '/security', '/tickets'].includes(path.replace(/\/$/, ''))
  const hasOverlay = useOverlay(s => s.overlay !== null)
  if (user && !allowedRole(user.role)) return <main className="container-wrap empty">
    <h1>此账号无法使用订阅中心</h1>
    <SessionControls user={user} denied onLogout={hide}/>
  </main>
  return <div className={workspace ? 'shell workspace' : 'shell'}>
    <Header workspace={workspace}/>
    <div className="page">
      <main className="container-wrap main-content">
        <Suspense fallback={<Loader/>}><Outlet/></Suspense>
      </main>
      <footer className="container-wrap site-footer">
        <Legal/>
      </footer>
    </div>
    {hasOverlay && !isPending && <Suspense fallback={<div className="modal-overlay" role="status" aria-label="正在加载"/>}><Dialogs user={user}/></Suspense>}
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
    createRoute({getParentRoute: () => rootRoute, path: '/index.html', component: PlansPage}),
    createRoute({getParentRoute: () => rootRoute, path: '/subscriptions', component: () => <Account page="subscriptions"/>}),
    createRoute({getParentRoute: () => rootRoute, path: '/orders', component: () => <Account page="orders"/>}),
    createRoute({getParentRoute: () => rootRoute, path: '/tickets', component: () => <Account page="tickets"/>}),
    createRoute({getParentRoute: () => rootRoute, path: '/notifications', component: () => <Account page="notifications"/>}),
    createRoute({getParentRoute: () => rootRoute, path: '/security', component: () => <Account page="security"/>}),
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
