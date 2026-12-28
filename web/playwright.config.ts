import { defineConfig } from '@playwright/test'

const env = {
  OCTOVIEW_GITHUB_TOKEN: 'fake-token',
  OCTOVIEW_ORG: 'acme',
  OCTOVIEW_ADDR: '127.0.0.1:18080',
  OCTOVIEW_GITHUB_API_URL: 'http://127.0.0.1:19090',
  OCTOVIEW_DB: 'test-results/e2e.db',
}

// Run through "make e2e", which builds both programs.
export default defineConfig({
  testDir: 'tests/e2e',
  timeout: 20_000,
  fullyParallel: true,
  workers: 4,
  outputDir: 'test-results/output',
  use: { baseURL: 'http://127.0.0.1:18080', channel: 'chrome' },
  webServer: [
    { command: '../bin/fakegithub -addr 127.0.0.1:19090', url: 'http://127.0.0.1:19090/logs/1' },
    {
      // Waits for the fake GitHub, because the first start syncs.
      command: 'mkdir -p test-results && rm -f test-results/e2e.db* && until curl -sf http://127.0.0.1:19090/logs/1 >/dev/null; do sleep 0.1; done && exec ../bin/octoview serve',
      url: 'http://127.0.0.1:18080/_api/meta',
      env,
    },
  ],
})
