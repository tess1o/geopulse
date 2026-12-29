import {defineConfig, devices} from '@playwright/test';

/**
 * @see https://playwright.dev/docs/test-configuration
 */
const isolatedSpecs = [
  '**/authentication.spec.js',
  '**/dashboard.spec.js',
  '**/gps-data.spec.js',
  '**/data-export-import.spec.js',
  '**/timeline.spec.js',
  '**/timeline-edits.spec.js',
  '**/timeline-edit-operations.spec.js',
  '**/timeline-edit-history.spec.js',
  '**/timeline-edit-recovery.spec.js',
  '**/timeline-edit-access-time.spec.js',
  '**/timeline-edit-portability.spec.js',
  '**/timeline-notes.spec.js',
  '**/location-time-display.spec.js',
  '**/user-registration.spec.js',
  '**/user-validation.spec.js',
  '**/geocoding-management-visibility.spec.js',
  '**/journey-insights.spec.js',
  '**/time-digest.spec.js',
  '**/location-sources.spec.js',
  '**/location-analytics.spec.js',
  '**/place-details.spec.js',
  '**/share-links.spec.js',
  '**/share-links-access.spec.js',
  '**/timeline-labels-management.spec.js',
  '**/trips-management.spec.js',
  '**/trip-workspace.spec.js',
  '**/friends.spec.js',
  '**/friends-map.spec.js',
  '**/favorites-management.spec.js',
  '**/geofences.spec.js',
  '**/timeline-map-interactions.spec.js',
  '**/timeline-reports.spec.js',
  '**/user-profile.spec.js',
  '**/geocoding-management.spec.js',
  '**/health.spec.js',
  '**/error-handling.spec.js',
  '**/notifications.spec.js',
  '**/admin-invitations.spec.js',
  '**/immich-integration.spec.js',
  '**/timeline-preferences.spec.js',
  '**/api-tokens.spec.js',
  '**/admin-users.spec.js',
  '**/timeline-edit-window-rebuild.spec.js',
  '**/gps-ingestion-contracts.spec.js',
  '**/geofence-ingestion.spec.js',
  '**/import-format-fidelity.spec.js',
  '**/resource-authorization.spec.js',
  '**/session-contracts.spec.js',
  '**/statistics-contracts.spec.js',
  '**/coverage.spec.js',
  '**/search.spec.js',
  '**/memories.spec.js',
];

// OIDC sign-in specs switch global auth settings (password login off, a single provider), which would
// break every other spec's password sign-in, so they run in their own project after all the others.
const oidcSpecs = [
  '**/oidc-auto-launch.spec.js',
  '**/oidc-account-linking.spec.js',
];

// The backend reaches the fake OIDC provider (demo-integrations) by its compose service name, and so must
// the browser. Inside the playwright-tests container Docker DNS resolves it; a browser on the host maps it
// to the published port.
const MOCK_OIDC_HOST = 'geopulse-demo-integrations-e2e';
const mockOidcBrowserArgs = (process.env.MOCK_OIDC_CONTROL_URL || '').includes(MOCK_OIDC_HOST)
  ? []
  : [`--host-resolver-rules=MAP ${MOCK_OIDC_HOST} 127.0.0.1`];

const parallelWorkers = Number.parseInt(
  process.env.PLAYWRIGHT_WORKERS || (process.env.CI ? '4' : '4'),
  10
);

export default defineConfig({
  testDir: './e2e',
  testMatch: isolatedSpecs,
  /* Run tests in files in parallel */
  fullyParallel: true,
  /* Fail the build on CI if you accidentally left test.only in the source code. */
  forbidOnly: !!process.env.CI,
  /* One retry absorbs a transient failure; a real failure no longer runs four times. */
  retries: 1,
  /* Worker count for parallel-safe specs. */
  workers: Number.isNaN(parallelWorkers) ? 4 : parallelWorkers,
  /* Reporter to use. See https://playwright.dev/docs/test-reporters */
  reporter: [
    ['html', { outputFolder: 'playwright-report' }],
    ['junit', { outputFile: 'test-results/results.xml' }],
    ['list'],
  ],
  /* Shared settings for all the projects below. See https://playwright.dev/docs/api/v1/class-testoptions. */
  use: {
    /* Base URL to use in actions like `await page.goto('/')`. */
    baseURL: process.env.BASE_URL || 'http://localhost:5556',

    /* Collect trace when retrying the failed test. See https://playwright.dev/docs/trace-viewer */
    trace: 'on-first-retry',
    
    /* Take screenshot on failure */
    screenshot: 'only-on-failure',
    
    /* Record video on the retry only: recording every first attempt costs CPU on the shared CI runner */
    video: 'on-first-retry',

    /* Accept all cookies and enable JavaScript */
    acceptDownloads: true,
    javaScriptEnabled: true,
    
    /* Ignore HTTPS errors in test environment */
    ignoreHTTPSErrors: true,

    /* Set viewport size */
    viewport: { width: 1280, height: 720 },

    /* Default timeout for actions */
    actionTimeout: 15000,
    navigationTimeout: 30000,
  },

  /* Configure projects for major browsers */
  projects: [
    {
      name: 'chromium',
      use: {
        ...devices['Desktop Chrome'],
        mapMode: 'RASTER',
      },
    },
    {
      name: 'chromium-vector',
      testMatch: [
        '**/timeline-map-interactions.spec.js',
        '**/favorites-management.spec.js',
        '**/friends-map.spec.js',
        '**/immich-integration.spec.js',
      ],
      use: {
        ...devices['Desktop Chrome'],
        mapMode: 'VECTOR',
      },
    },

    {
      name: 'chromium-timeline-vector',
      testMatch: ['**/timeline-edit-vector.spec.js'],
      use: { ...devices['Desktop Chrome'], mapMode: 'VECTOR' },
    },
    {
      name: 'chromium-timeline-mobile',
      testMatch: ['**/timeline-edit-mobile.spec.js', '**/timeline-date-picker-mobile.spec.js'],
      use: { ...devices['Pixel 7'], mapMode: 'RASTER' },
    },

    ...(process.env.DEMO_BASE_URL ? [{
      name: 'chromium-timeline-demo',
      testMatch: ['**/timeline-edit-demo.spec.js'],
      use: { ...devices['Desktop Chrome'], baseURL: process.env.DEMO_BASE_URL },
    }] : []),

    {
      // Runs once the projects above have finished (a failure there skips it), one test at a time:
      // each test owns the global auth settings while it runs. One worker, so the spec files do not
      // overlap either.
      name: 'chromium-oidc',
      testMatch: oidcSpecs,
      dependencies: ['chromium', 'chromium-vector', 'chromium-timeline-vector', 'chromium-timeline-mobile', ...(process.env.DEMO_BASE_URL ? ['chromium-timeline-demo'] : [])],
      fullyParallel: false,
      workers: 1,
      use: {
        ...devices['Desktop Chrome'],
        mapMode: 'RASTER',
        launchOptions: { args: mockOidcBrowserArgs },
      },
    },

    // Uncomment to test on Firefox and Safari
    // {
    //   name: 'firefox',
    //   use: { ...devices['Desktop Firefox'] },
    // },

    // {
    //   name: 'webkit',
    //   use: { ...devices['Desktop Safari'] },
    // },

    /* Test against mobile viewports. */
    // {
    //   name: 'Mobile Chrome',
    //   use: { ...devices['Pixel 5'] },
    // },
    // {
    //   name: 'Mobile Safari',
    //   use: { ...devices['iPhone 12'] },
    // },

    /* Test against branded browsers. */
    // {
    //   name: 'Microsoft Edge',
    //   use: { ...devices['Desktop Edge'], channel: 'msedge' },
    // },
    // {
    //   name: 'Google Chrome',
    //   use: { ...devices['Desktop Chrome'], channel: 'chrome' },
    // },
  ],

  /* Global setup and teardown */
  globalSetup: './setup/global-setup.js',
  globalTeardown: './setup/global-teardown.js',

  /* Run your local dev server before starting the tests */
  // webServer: {
  //   command: 'npm run start',
  //   url: 'http://127.0.0.1:3000',
  //   reuseExistingServer: !process.env.CI,
  // },

  /* Test timeout */
  timeout: 60000,
  expect: {
    timeout: 10000,
  },

  /* Output directories */
  outputDir: 'test-results/',
});
