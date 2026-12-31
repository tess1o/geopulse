import config from './playwright.config.js';

// The full Chromium: its headless shell does not allow the clipboard on a host that is not https.
config.use.channel = 'chromium';
config.use.launchOptions = {
  ...config.use.launchOptions,
  args: [...(config.use.launchOptions?.args || []), `--unsafely-treat-insecure-origin-as-secure=${new URL(process.env.BASE_URL).origin}`],
};
config.outputDir = '/reports/results';

export default config;
