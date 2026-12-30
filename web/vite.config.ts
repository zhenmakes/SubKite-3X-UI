// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { readFileSync } from 'node:fs'
import { posix } from 'node:path'
import react from '@vitejs/plugin-react'
import tailwind from '@tailwindcss/vite'
import { defineConfig, type Connect, type Plugin } from 'vite'

// Serve only these two repository files, and publish identical copies offline.
function legalNotices(): Plugin {
  const files = ['LICENSE', 'NOTICE'].map(name => ({
    fileName: name + '.txt',
    source: readFileSync(new URL('../' + name, import.meta.url)),
  }))
  return {
    name: 'subkite-legal-notices',
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const file = files.find(f => req.url?.split('?')[0] === '/' + f.fileName)
        if (!file) return next()
        res.setHeader('Content-Type', 'text/plain; charset=utf-8')
        res.end(file.source)
      })
    },
    generateBundle() {
      for (const file of files) this.emitFile({type: 'asset', ...file})
    },
  }
}

// Mirror the two static sites in development and preview. Never fall back
// to the other entry's HTML when resolving an in-app route.
function entryRoutes(admin: boolean): Plugin {
  const html = admin ? '/admin.html' : '/index.html'
  const routes = new Set(admin ? ['/', '/admin', '/security'] :
    ['/', '/orders', '/subscriptions', '/tickets', '/notifications', '/security', '/guide'])
  const serve: Connect.NextHandleFunction = (req, res, next) => {
    let path: string
    try {
      path = posix.normalize(decodeURIComponent(req.url?.split('?')[0] || '/').replaceAll('\\', '/'))
    } catch {
      res.statusCode = 400
      return res.end('Bad Request')
    }
    if (path.startsWith('/api/') || (!admin && path.startsWith('/sub/'))) return next()
    res.setHeader('Cross-Origin-Resource-Policy', 'same-origin')
    if (routes.has(path.replace(/\/$/, '') || '/')) req.url = html
    // Vite also serves /name from /name.html in MPA mode.
    else if ((path.toLowerCase().endsWith('.html') && path !== html) ||
      path.startsWith(admin ? '/assets/' : '/admin-assets/') ||
      (admin ? /^\/(index\/?$|sub\/|src\/main\.tsx)/i : /^\/(admin\/?$|src\/admin)/i).test(path)) {
      res.statusCode = 404
      return res.end('Not Found')
    }
    next()
  }
  return {
    name: 'subkite-entry-routes',
    configureServer(server) { server.middlewares.use(serve) },
    configurePreviewServer(server) { server.middlewares.use(serve) },
  }
}

export default defineConfig(({command, mode}) => {
  const admin = mode === 'admin' || (command !== 'build' && process.env.SUBKITE_ENTRY === 'admin')
  const backend = process.env.SUBKITE_DEV_PROXY || (admin ? 'http://127.0.0.1:18093' : 'http://127.0.0.1:18090')
  const proxy: Record<string, string> = {'/api': backend}
  if (!admin) proxy['/sub/'] = backend
  return {
    appType: 'mpa',
    plugins: [react(), tailwind(), legalNotices(), entryRoutes(admin)],
    define: {'import.meta.env.SUBKITE_ADMIN': admin},
    cacheDir: admin ? 'node_modules/.vite-admin' : 'node_modules/.vite',
    server: {proxy, cors: false, port: admin ? 5174 : 5173, strictPort: true},
    preview: {proxy, cors: false},
    build: {
      target: 'es2022',
      emptyOutDir: !admin,
      assetsDir: admin ? 'admin-assets' : 'assets',
      rollupOptions: {input: admin ? 'admin.html' : 'index.html'},
    },
  }
})
