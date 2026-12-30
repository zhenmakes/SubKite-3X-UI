// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { defineConfig } from '@playwright/test'

import {adminURL, userURL} from './e2e/portals'

function portalServer(url: string, apiPort: number, entry: 'user' | 'admin') {
  const port = new URL(url).port
  return {
    command: 'node ./node_modules/vite/bin/vite.js --host 127.0.0.1 --port ' + port + ' --strictPort',
    url,
    env: {SUBKITE_DEV_PROXY: 'http://127.0.0.1:' + apiPort, SUBKITE_ENTRY: entry},
    reuseExistingServer: false,
    stderr: 'ignore' as const,
    timeout: 25_000,
  }
}

export default defineConfig({
  testDir: './e2e',
  outputDir: '../.local/playwright',
  workers: 1,
  reporter: 'dot',
  timeout: 60_000,
  expect: {timeout: 12_000},
  use: {
    baseURL: userURL,
    browserName: 'chromium',
    channel: process.env.SUBKITE_BROWSER_CHANNEL || 'chrome',
    headless: true,
    viewport: {width: 1440, height: 1000},
    locale: 'zh-CN',
    trace: 'off',
    screenshot: 'off',
    video: 'off',
  },
  webServer: [
    portalServer(userURL, 18090, 'user'),
    portalServer(adminURL, 18093, 'admin'),
  ],
})
