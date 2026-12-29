// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { defineConfig } from '@playwright/test'

const baseURL = 'http://127.0.0.1:18192'

export default defineConfig({
  testDir: './e2e',
  outputDir: '../.local/playwright',
  workers: 1,
  reporter: 'dot',
  timeout: 60_000,
  expect: {timeout: 12_000},
  use: {
    baseURL,
    browserName: 'chromium',
    channel: process.env.SUBKITE_BROWSER_CHANNEL || 'chrome',
    headless: true,
    viewport: {width: 1440, height: 1000},
    locale: 'zh-CN',
    trace: 'off',
    screenshot: 'off',
    video: 'off',
  },
  webServer: {
    command: 'node ./node_modules/vite/bin/vite.js --host 127.0.0.1 --port 18192 --strictPort',
    url: baseURL,
    env: {SUBKITE_DEV_PROXY: 'http://127.0.0.1:18090'},
    reuseExistingServer: false,
    stderr: 'ignore',
    timeout: 25_000,
  },
})
