// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { lazy, StrictMode, Suspense, useEffect } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClientProvider } from '@tanstack/react-query'
import { createRootRoute, createRoute, createRouter, Link, Outlet, RouterProvider, useRouterState } from '@tanstack/react-router'
import { Headset, RefreshCw, ShieldCheck } from 'lucide-react'
import '@fontsource-variable/inter'
import './style.css'
import './account.css'
import './notifications.css'
import { query, refresh, useSession, useSetup, useSite } from './api/admin'
import { allowedRole } from './entry'
import { Button, Failure, Legal, Loader, SiteLogo } from './ui'
import { SessionControls } from './session-controls'
import { ThemePicker } from './theme'

const AdminLogin = lazy(() => import('./admin-login').then(m => ({default: m.AdminLogin})))
const Setup = lazy(() => import('./setup'))
const Admin = lazy(() => import('./admin').then(m => ({default: m.Admin})))
const Tickets = lazy(() => import('./tickets').then(m => ({default: m.Tickets})))
const Security = lazy(() => import('./security').then(m => ({default: m.Security})))

export function Startup() {
  const {data, error, isPending, isFetching, refetch} = useSetup()
  if (isPending) return <Loader/>
  if (error) return <main className="container-wrap empty">
    <h1>无法读取安装状态</h1><Failure error={error} retry={refetch}/>
  </main>
  if (!data.initialized) return <Suspense fallback={<Loader/>}>
    <Setup status={data} retry={() => void refetch()} checking={isFetching}/>
  </Suspense>
  return <Layout/>
}

function Layout() {
  const {data: user, error, isPending, refetch} = useSession()
  const home = useRouterState({select: state => state.location.pathname !== '/security'})
  const site = useSite()
  const name = site.data?.siteName || 'SubKite'
  useEffect(() => { document.title = name + ' 管理后台' }, [name])

  if (isPending) return <Loader/>
  if (error) return <main className="container-wrap empty">
    <h1>无法确认登录状态</h1><Failure error={error} retry={refetch}/>
  </main>
  if (!user) return <Suspense fallback={<Loader/>}><AdminLogin site={site.data}/></Suspense>
  if (!allowedRole(user.role)) return <main className="container-wrap empty">
    <h1>此页面仅限管理员或客服使用。</h1>
    <SessionControls user={user} denied/>
  </main>
  return <div className="shell workspace" key={user.id + user.role}>
    <header className="site-header">
      <div className="container-wrap topbar">
        <Link to="/" className="logo" aria-label={name + ' 管理后台'} title={name}>
          <SiteLogo url={site.data?.logoUrl}/><span>{name}</span>
        </Link>
        <nav aria-label="主导航">
          <Link to="/" activeOptions={{exact: true}} className={home ? 'active' : undefined}>
            {user.role === 'support' ? <><Headset/>客服工作台</> : <><ShieldCheck/>运营管理</>}
          </Link>
        </nav>
        <div className="session">
          <div className="session-controls">
            <ThemePicker placement="sidebar"/>
            <SessionControls user={user}/>
          </div>
        </div>
      </div>
      {site.error && <div className="logout-error"><Failure error={site.error} retry={site.refetch}/></div>}
    </header>
    <div className="page">
      <main className="container-wrap main-content">
        <Suspense fallback={<Loader/>}><Outlet/></Suspense>
      </main>
      <footer className="container-wrap site-footer"><Legal/></footer>
    </div>
  </div>
}

function Workspace({security = false}: {security?: boolean}) {
  const {data: user} = useSession()
  if (!user || !allowedRole(user.role)) return null
  const staff = user.role === 'support'
  return <div className="account-view">
    <header className="section-head">
      <h1>{security ? '账户安全' : staff ? '客服工作台' : '运营管理'}</h1>
      <button className="help-link" onClick={() => refresh()}><RefreshCw size={15}/>刷新</button>
    </header>
    {security ? <Security user={user}/> : staff ? <Tickets user={user} staff/> : <Admin user={user}/>}
  </div>
}

const root = createRootRoute({
  component: Startup,
  notFoundComponent: () => <div className="empty">
    <h1>页面不存在</h1><Button asChild><Link to="/">返回工作台</Link></Button>
  </div>,
})
const router = createRouter({
  routeTree: root.addChildren([
    createRoute({getParentRoute: () => root, path: '/', component: Workspace}),
    createRoute({getParentRoute: () => root, path: '/admin', component: Workspace}),
    createRoute({getParentRoute: () => root, path: '/admin.html', component: Workspace}),
    createRoute({getParentRoute: () => root, path: '/security', component: () => <Workspace security/>}),
  ]),
  scrollRestoration: true,
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={query}><RouterProvider router={router}/></QueryClientProvider>
  </StrictMode>
)
