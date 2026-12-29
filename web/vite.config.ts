// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { readFileSync } from 'node:fs'
import react from '@vitejs/plugin-react'
import tailwind from '@tailwindcss/vite'
import { defineConfig, type Plugin } from 'vite'

const backend = process.env.SUBKITE_DEV_PROXY || 'http://127.0.0.1:18090'
const proxy = { '/api': backend, '/sub/': backend }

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

export default defineConfig({
  plugins: [react(), tailwind(), legalNotices()],
  server: { proxy },
  preview: { proxy },
  build: { target: 'es2022' },
})
