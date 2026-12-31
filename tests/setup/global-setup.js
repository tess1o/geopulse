import { rmSync } from 'node:fs';
import path from 'node:path';
import { TestConfig } from '../config/test-config.js';

// Tells the tests which backend runs (TestConfig.IS_GO_BACKEND); the workers inherit the environment. The version of the
// Go backend ends with -go (docker-compose.e2e.go.yml).
async function detectBackend() {
  if (process.env.E2E_BACKEND) return;
  try {
    const response = await fetch(`${TestConfig.API_BASE_URL}/api/v1/system/version`, { signal: AbortSignal.timeout(5000) });
    process.env.E2E_BACKEND = /-go"/.test(await response.text()) ? 'go' : 'java';
  } catch (error) {
    console.warn(`⚠️ Backend not recognized, assuming java: ${error.message}`);
    process.env.E2E_BACKEND = 'java';
  }
}

export default async function globalSetup() {
  console.log('🚀 Starting global test setup...');

  try {
    rmSync(path.resolve('test-results/network'), { recursive: true, force: true });
    // For now, just log that setup is starting
    // The backend will create the schema via Flyway migrations
    // Individual tests will create their own test data as needed
    
    await detectBackend();
    console.log(`Backend: ${process.env.E2E_BACKEND}`);
    console.log('✅ Global test setup completed successfully');
  } catch (error) {
    console.error('❌ Global test setup failed:', error);
    process.exit(1);
  }
}
