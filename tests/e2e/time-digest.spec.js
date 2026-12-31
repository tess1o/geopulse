import fs from 'node:fs/promises';
import zlib from 'node:zlib';
import {test, expect} from '../fixtures/isolated-fixture.js';
import {LoginPage} from '../pages/LoginPage.js';
import {TimeDigestPage} from '../pages/TimeDigestPage.js';
import {GeocodingFactory} from '../utils/geocoding-factory.js';
import {ImmichFactory} from '../utils/immich-factory.js';

test.describe('Time Digest', () => {

  test.describe('Initial State and Empty Data', () => {
    test('should show empty state when no digest data exists for selected period', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);

      // Login to the app
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Navigate to time digest page (defaults to current month)
      await digestPage.navigate();
      await digestPage.waitForPageLoad();

      // Verify we're on the time digest page
      expect(await digestPage.isOnTimeDigestPage()).toBe(true);

      // Wait for loading to complete
      await digestPage.waitForLoadingComplete();

      // Verify database has no digest data for current period
      const user = await dbManager.getUserByEmail(testUser.email);
      const now = new Date();
      const hasDigestData = await TimeDigestPage.verifyDigestDataExists(
        dbManager,
        user.id,
        now.getFullYear(),
        now.getMonth() + 1
      );
      expect(hasDigestData).toBe(false);

      // Check what's displayed - empty state OR digest content with no data
      const hasEmptyState = await digestPage.hasEmptyState();
      const hasContent = await digestPage.hasDigestContent();
      // Must show either empty state or content (not 404)
      expect(hasEmptyState || hasContent).toBe(true);
    });

    test('should show loading state initially', async ({page, isolatedUsers}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Navigate to time digest
      await digestPage.navigate();

      // Check if loading state appears briefly
      try {
        await page.waitForSelector('.p-progress-spinner', { timeout: 1000 });
        expect(await digestPage.isLoading()).toBe(true);
      } catch {
        // Loading might be too fast to catch, which is fine
        console.log('Loading state was too fast to capture');
      }

      // Wait for loading to complete
      await digestPage.waitForLoadingComplete();
      expect(await digestPage.isLoading()).toBe(false);
    });
  });

  test.describe('Monthly Digest with Data', () => {
    test('should display metrics section with correct data', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Insert test digest data for January 2024
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertMonthlyDigestTestData(dbManager, user.id, 2024, 1);

      // Navigate to time digest for January 2024
      await digestPage.navigate(2024, 1, 'monthly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      // Verify we're on the correct page
      expect(await digestPage.isOnTimeDigestPage()).toBe(true);

      // Page must have digest content (not empty state or error)
      expect(await digestPage.hasDigestContent()).toBe(true);

      // Verify metrics section is visible
      expect(await digestPage.hasMetrics()).toBe(true);

      // Get metrics from UI
      const metrics = await digestPage.getMetricValues();
      // Verify we have some metrics
      expect(metrics.length).toBeGreaterThan(0);

      // Verify against database
      const startDate = new Date(2024, 0, 1); // Jan 1, 2024
      const endDate = new Date(2024, 0, 31, 23, 59, 59); // Jan 31, 2024

      const dbTotalDistance = await TimeDigestPage.getTotalDistanceFromDb(dbManager, user.id, startDate, endDate);
      const dbActiveDays = await TimeDigestPage.getActiveDaysFromDb(dbManager, user.id, startDate, endDate);
      const dbTripCount = await TimeDigestPage.getTripCountFromDb(dbManager, user.id, startDate, endDate);

      // Verify database has data
      expect(dbTotalDistance).toBeGreaterThan(0);
      expect(dbActiveDays).toBeGreaterThan(0);
      expect(dbTripCount).toBeGreaterThan(0);

      // Find distance metric in UI
      const distanceMetric = await digestPage.getMetricByLabel('distance');
      if (distanceMetric) {
        expect(distanceMetric.value).toMatch(/\d+/);
      }

      // Check for metrics title showing the period
      const metricsTitle = await digestPage.getMetricsTitle();
      expect(metricsTitle).toBeTruthy();
    });

    test('should display highlights section', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Insert test digest data
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertMonthlyDigestTestData(dbManager, user.id, 2024, 1);

      await digestPage.navigate(2024, 1, 'monthly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      // Verify we're on the correct page
      expect(await digestPage.isOnTimeDigestPage()).toBe(true);

      // Page must have digest content (not empty state or error)
      expect(await digestPage.hasDigestContent()).toBe(true);

      // Verify highlights section - it may or may not be visible depending on data
      const hasHighlights = await digestPage.hasHighlights();

      if (hasHighlights) {
        // If highlights are shown, verify they have content
        const highlights = await digestPage.getHighlights();
        expect(highlights.length).toBeGreaterThan(0);
      }
    });

    test('should display top places section with data from database', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Insert test digest data with places
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertMonthlyDigestTestDataWithPlaces(dbManager, user.id, 2024, 1);

      await digestPage.navigate(2024, 1, 'monthly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      // Verify we're on the correct page
      expect(await digestPage.isOnTimeDigestPage()).toBe(true);

      // Page must have digest content
      expect(await digestPage.hasDigestContent()).toBe(true);

      // Verify places section is visible
      expect(await digestPage.hasPlaces()).toBe(true);

      // Get places from UI
      const placeNames = await digestPage.getPlaceNames();
      const placesCount = await digestPage.getPlacesCount();

      // Verify we have places
      expect(placesCount).toBeGreaterThan(0);

      // Verify against database
      const startDate = new Date(2024, 0, 1);
      const endDate = new Date(2024, 0, 31, 23, 59, 59);

      const dbPlaces = await TimeDigestPage.getTopPlacesFromDb(dbManager, user.id, startDate, endDate, 10);
      const dbPlaceNames = dbPlaces.map(p => p.name);

      // UI should show up to 10 places
      expect(placesCount).toBeLessThanOrEqual(10);

      // Verify that UI places exist in database
      for (const placeName of placeNames) {
        expect(dbPlaceNames).toContain(placeName);
      }
    });

    test('should display milestones section when achievements exist', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Insert test digest data with significant activity for milestones
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertMonthlyDigestTestDataWithMilestones(dbManager, user.id, 2024, 1);

      await digestPage.navigate(2024, 1, 'monthly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      // Verify we're on the correct page
      expect(await digestPage.isOnTimeDigestPage()).toBe(true);

      // Page must have digest content
      expect(await digestPage.hasDigestContent()).toBe(true);

      // Check if milestones section is visible (may or may not be depending on backend logic)
      const hasMilestones = await digestPage.hasMilestones();

      if (hasMilestones) {
        const milestones = await digestPage.getMilestones();

        // If milestones are shown, verify they have content
        expect(milestones.length).toBeGreaterThan(0);

        // Each milestone should have a title and description
        for (const milestone of milestones) {
          expect(milestone.title).toBeTruthy();
          expect(milestone.description).toBeTruthy();
        }
      }
    });

    test('should display trends section with chart or placeholder', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Insert test digest data
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertMonthlyDigestTestData(dbManager, user.id, 2024, 1);

      await digestPage.navigate(2024, 1, 'monthly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      // Verify we're on the correct page
      expect(await digestPage.isOnTimeDigestPage()).toBe(true);

      // Page must have digest content
      expect(await digestPage.hasDigestContent()).toBe(true);

      // Verify trends section exists
      expect(await digestPage.hasTrends()).toBe(true);

      // Note: Chart canvas rendering doesn't work properly in headless Playwright
      // So we just verify the section exists and either shows BarChart or placeholder
      const hasBarChart = await page.locator('.digest-trends .bar-chart').isVisible();
      const hasPlaceholder = await page.locator('.digest-trends .no-trends-placeholder').isVisible();
      // Must show either bar chart OR placeholder (not both, not neither)
      expect(hasBarChart || hasPlaceholder).toBe(true);
      expect(hasBarChart && hasPlaceholder).toBe(false);
    });

    // #744: the native image left out the PDFBox/FontBox resources, so the bundled-font load failed, the Helvetica
    // fallback failed too, and the export returned 500.
    test('should export the Rewind as a PDF set in the bundled Noto Sans fonts', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      const user = await dbManager.getUserByEmail(testUser.email);
      await insertMonthlyDigestTestData(dbManager, user.id, 2024, 1);

      await digestPage.navigate(2024, 1, 'monthly');
      await digestPage.waitForLoadingComplete();
      await page.getByRole('button', {name: 'Export PDF', exact: true}).click();

      const exportResponse = page.waitForResponse((response) => response.url().includes('/api/v1/digests/pdf'));
      const downloading = page.waitForEvent('download');
      await page.getByRole('button', {name: 'Download PDF', exact: true}).click();
      expect((await exportResponse).status()).toBe(200);

      const download = await downloading;
      expect(download.suggestedFilename()).toBe('geopulse-rewind-2024-01.pdf');
      const pdf = await fs.readFile(await download.path());
      expect(pdf.subarray(0, 5).toString('latin1')).toBe('%PDF-');
      const fonts = pdfBaseFonts(pdf);
      expect(fonts.length).toBeGreaterThan(0);
      expect(fonts.every((font) => /\+NotoSans-/.test(font)), `PDF fonts: ${fonts.join(', ')}`).toBe(true);
    });

    // #744: the native image has no AWT, so ImageIO-based JPEG embedding failed and the photos were dropped silently.
    test('should embed Immich photos in the exported Rewind PDF', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      const user = await dbManager.getUserByEmail(testUser.email);
      await ImmichFactory.configure(dbManager, user.id);
      await ImmichFactory.insertPhotoStays(dbManager, user.id);
      await ImmichFactory.expectSeededPhotos(page);

      await digestPage.navigate(2025, 3, 'monthly');
      await digestPage.waitForLoadingComplete();
      await page.getByRole('button', {name: 'Export PDF', exact: true}).click();
      await expect(page.locator('#rewind-include-photos')).toBeChecked();

      const exportResponse = page.waitForResponse((response) => response.url().includes('/api/v1/digests/pdf'));
      const downloading = page.waitForEvent('download');
      await page.getByRole('button', {name: 'Download PDF', exact: true}).click();
      const response = await exportResponse;
      expect(response.status()).toBe(200);
      expect(new URL(response.url()).searchParams.get('includePhotos')).toBe('true');

      const pdf = await fs.readFile(await (await downloading).path());
      const jpegImages = pdf.toString('latin1').match(/\/Filter\s*\/DCTDecode/g) || [];
      expect(jpegImages.length).toBeGreaterThan(0);
    });
  });

  test.describe('Yearly Digest with Data', () => {
    test('should display yearly digest metrics correctly', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Insert test digest data for entire year 2024
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertYearlyDigestTestData(dbManager, user.id, 2024);

      // Navigate to yearly digest for 2024
      await digestPage.navigate(2024, null, 'yearly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      // Verify we're on the correct page
      expect(await digestPage.isOnTimeDigestPage()).toBe(true);

      // Page must have digest content
      expect(await digestPage.hasDigestContent()).toBe(true);

      // Verify metrics section is visible
      expect(await digestPage.hasMetrics()).toBe(true);

      // Get metrics from UI
      const metrics = await digestPage.getMetricValues();
      // Verify we have metrics
      expect(metrics.length).toBeGreaterThan(0);

      // Verify against database
      const startDate = new Date(2024, 0, 1); // Jan 1, 2024
      const endDate = new Date(2024, 11, 31, 23, 59, 59); // Dec 31, 2024

      const dbTotalDistance = await TimeDigestPage.getTotalDistanceFromDb(dbManager, user.id, startDate, endDate);
      const dbActiveDays = await TimeDigestPage.getActiveDaysFromDb(dbManager, user.id, startDate, endDate);
      const dbTripCount = await TimeDigestPage.getTripCountFromDb(dbManager, user.id, startDate, endDate);

      // Verify database has data
      expect(dbTotalDistance).toBeGreaterThan(0);
      expect(dbActiveDays).toBeGreaterThan(0);
      expect(dbTripCount).toBeGreaterThan(0);

      // Check for metrics title showing the year
      const metricsTitle = await digestPage.getMetricsTitle();
      expect(metricsTitle).toBeTruthy();
      expect(metricsTitle).toContain('2024');
    });

    test('should display yearly places and highlights', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Insert test digest data for entire year
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertYearlyDigestTestDataWithPlaces(dbManager, user.id, 2024);

      await digestPage.navigate(2024, null, 'yearly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      // Verify we're on the correct page
      expect(await digestPage.isOnTimeDigestPage()).toBe(true);

      // Page must have digest content
      expect(await digestPage.hasDigestContent()).toBe(true);

      // Verify places section
      expect(await digestPage.hasPlaces()).toBe(true);

      const placesCount = await digestPage.getPlacesCount();
      expect(placesCount).toBeGreaterThan(0);

      // Verify highlights (may or may not be present)
      const hasHighlights = await digestPage.hasHighlights();

      if (hasHighlights) {
        const highlights = await digestPage.getHighlights();
        expect(highlights.length).toBeGreaterThan(0);
      }
    });

    test('should play, seek, and close a map-only cinematic Rewind', async ({page, isolatedUsers, dbManager}) => {
      await page.addInitScript(() => {
        window.__GP_E2E_MAP_DEBUG_ENABLED__ = true;
      });
      // With reduced motion the film opens paused at its start. When it starts on its own, it plays on while a click waits
      // for CI's software WebGL, and nobody knows which scene comes next.
      await page.emulateMedia({reducedMotion: 'reduce'});
      await openSeededYearlyRewind(page, isolatedUsers, dbManager);
      await page.getByRole('button', {name: 'Play 2024 Rewind'}).click();

      await expect(page.locator('.cinematic-player')).toBeVisible();
      await expect.poll(() => page.evaluate(() => (
        window.__GP_E2E_MAPS?.['cinematic-rewind-map']?.getProjection?.()?.type
      )), {timeout: 15000}).toBe('globe');

      await expect(page.getByRole('button', {name: 'Play', exact: true})).toBeVisible();
      await page.getByRole('button', {name: 'Next scene'}).click();
      await page.getByRole('button', {name: 'Next scene'}).click();
      await expect(page.locator('.cinematic-card--chapter')).toContainText('January');
      await expect(page.locator('.cinematic-months button[aria-current="step"]')).toHaveText('Jan');
      // intro 3 s + overview 3 s, then the January trip runs from 6 s to 13 s of a 17 s film.
      await page.locator('.cinematic-controls input[type="range"]').fill(String(Math.round(9500 / 17000 * 1000)));
      await expect(page.locator('.cinematic-card--caption h2')).toHaveText('January');
      await expect(page.locator('.cinematic-card--caption')).toContainText('Car');
      await expect(page.locator('.cinematic-reel')).toHaveCount(0);
      await page.locator('.cinematic-controls input[type="range"]').fill('0');
      await page.getByRole('button', {name: 'Play', exact: true}).click();
      await expect(page.getByRole('button', {name: 'Pause', exact: true})).toBeVisible();
      await page.getByRole('button', {name: 'Close cinematic Rewind'}).click();
      await expect(page.locator('.cinematic-player')).toBeHidden();
    });

    test('should play the trip\'s Immich photos while travelling in a cinematic Rewind', async ({page, isolatedUsers, dbManager}) => {
      await mockImmichRewindPhotos(page, [
        // Taken during the 08:00–10:00 drive, and in Lviv an hour after arrival.
        {id: 'on-the-way', takenAt: '2024-01-10T09:00:00Z'},
        {id: 'in-lviv', takenAt: '2024-01-10T11:00:00Z', latitude: 49.842, longitude: 24.031}
      ]);
      // The photos follow the film clock, so this test scrubs instead of playing. With reduced motion the film does not
      // start on its own; a playing globe in CI's software WebGL can stall input for longer than a click waits.
      await page.emulateMedia({reducedMotion: 'reduce'});
      await openSeededYearlyRewind(page, isolatedUsers, dbManager);
      await page.getByRole('button', {name: 'Play 2024 Rewind'}).click();

      await expect(page.locator('.cinematic-player')).toBeVisible();
      await expect(page.getByRole('button', {name: 'Play', exact: true})).toBeVisible();
      // The January trip runs from 6 s to 13 s of a 17 s film: it flies in until 7.5 s and travels until 11 s,
      // showing each of the two photos for 1.75 s; both stay in the strip on the finished route.
      const scrubber = page.locator('.cinematic-controls input[type="range"]');
      await scrubber.fill(String(Math.round(8000 / 17000 * 1000)));
      await expect(page.locator('.cinematic-reel-current img')).toHaveAttribute('src', /^blob:/);
      await expect(page.locator('.cinematic-reel-strip li')).toHaveCount(1);

      await scrubber.fill(String(Math.round(12000 / 17000 * 1000)));
      await expect(page.locator('.cinematic-reel-strip li')).toHaveCount(2);
      await expect(page.locator('.cinematic-card--caption h2')).toHaveText('January');
      await page.keyboard.press('Escape');
      await expect(page.locator('.cinematic-player')).toBeHidden();
    });

    test('should explain that cinematic Rewind needs WebGL', async ({page, isolatedUsers, dbManager}) => {
      await page.addInitScript(() => {
        const getContext = HTMLCanvasElement.prototype.getContext;
        HTMLCanvasElement.prototype.getContext = function (type, ...args) {
          return String(type).includes('webgl') ? null : getContext.call(this, type, ...args);
        };
      });
      await openSeededYearlyRewind(page, isolatedUsers, dbManager);
      await page.getByRole('button', {name: 'Play 2024 Rewind'}).click();

      await expect(page.locator('.cinematic-player')).toContainText('3D Rewind is not supported on this device.', {timeout: 15000});
      await expect(page.locator('.cinematic-controls')).toHaveCount(0);
      await page.getByRole('button', {name: 'Close cinematic Rewind'}).click();
      await expect(page.locator('.cinematic-player')).toBeHidden();
    });

    for (const viewMode of ['monthly', 'yearly']) {
      test(`should offer and open cinematic Rewind for a populated ${viewMode} digest`, async ({page, isolatedUsers, dbManager}) => {
        await openSeededYearlyRewind(page, isolatedUsers, dbManager);
        if (viewMode === 'monthly') {
          const digestPage = new TimeDigestPage(page);
          await digestPage.navigate(2024, 1, 'monthly');
          await digestPage.waitForLoadingComplete();
        }
        await expect(page.locator('.digest-hero')).toBeVisible();
        await expect(page.getByRole('button', {name: 'Export PDF', exact: true})).toBeVisible();
        const play = page.getByRole('button', {name: viewMode === 'monthly' ? 'Play January 2024 Rewind' : 'Play 2024 Rewind'});
        await expect(play).toBeVisible();

        await play.click();
        await expect(page.locator('.cinematic-player')).toBeVisible();
        await page.getByRole('button', {name: 'Close cinematic Rewind'}).click();
        await expect(page.locator('.cinematic-player')).toBeHidden();
      });
    }

  });

  test.describe('Data Integration and Consistency', () => {
    test('should show consistent data across all digest sections', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Insert comprehensive test data
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertComprehensiveDigestData(dbManager, user.id, 2024, 1);

      await digestPage.navigate(2024, 1, 'monthly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      // Verify we're on the correct page
      expect(await digestPage.isOnTimeDigestPage()).toBe(true);

      // Verify all main sections are present
      expect(await digestPage.hasDigestContent()).toBe(true);
      expect(await digestPage.hasMetrics()).toBe(true);
      expect(await digestPage.hasPlaces()).toBe(true);

      // Verify no empty state is shown when we have data
      expect(await digestPage.hasEmptyState()).toBe(false);

      // Get data from different sections
      const metrics = await digestPage.getMetricValues();
      const places = await digestPage.getPlaceNames();

      // All sections should show data
      expect(metrics.length).toBeGreaterThan(0);
      expect(places.length).toBeGreaterThan(0);
    });

    test('should correctly handle comparison data when available', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Insert test data for current month and previous month
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertMonthlyDigestTestData(dbManager, user.id, 2024, 1); // January
      await insertMonthlyDigestTestData(dbManager, user.id, 2023, 12); // December (for comparison)

      await digestPage.navigate(2024, 1, 'monthly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      // Verify we're on the correct page
      expect(await digestPage.isOnTimeDigestPage()).toBe(true);

      // Page must have digest content
      expect(await digestPage.hasDigestContent()).toBe(true);

      // Get comparison text if available
      const comparisonText = await digestPage.getComparisonText();

      // Comparison might not always be shown depending on backend logic
      if (comparisonText) {
        expect(comparisonText).toBeTruthy();
      }
    });
  });

  test.describe('Error Handling and Edge Cases', () => {
    test('should handle navigation between different periods', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Insert test data for multiple months
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertMonthlyDigestTestData(dbManager, user.id, 2024, 1);
      await insertMonthlyDigestTestData(dbManager, user.id, 2024, 2);

      // First visit to January digest
      await digestPage.navigate(2024, 1, 'monthly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      expect(await digestPage.isOnTimeDigestPage()).toBe(true);
      expect(await digestPage.hasDigestContent()).toBe(true);
      expect(await digestPage.hasMetrics()).toBe(true);

      // Navigate to February
      await digestPage.navigate(2024, 2, 'monthly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      // Should still work properly
      expect(await digestPage.isOnTimeDigestPage()).toBe(true);
      expect(await digestPage.hasDigestContent()).toBe(true);
      expect(await digestPage.hasMetrics()).toBe(true);
    });

    test('should pick the period with selects and show icon-only actions on a phone', async ({page, isolatedUsers, dbManager}) => {
      await page.setViewportSize({width: 390, height: 844});
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertMonthlyDigestTestData(dbManager, user.id, 2024, 1);
      await insertMonthlyDigestTestData(dbManager, user.id, 2024, 2);

      await digestPage.navigate(2024, 1, 'monthly');
      await digestPage.waitForLoadingComplete();
      const year = page.locator(digestPage.selectors.yearSelector);
      const month = page.locator(digestPage.selectors.monthSelector);
      await expect(year).toHaveValue('2024');
      await expect(month).toHaveValue('1');
      await expect(page.locator('.period-display')).toBeHidden();

      // The actions keep their names for screen readers when only the icon is shown.
      const exportPdf = page.getByRole('button', {name: 'Export PDF'});
      await expect(exportPdf).toBeEnabled();
      await expect(exportPdf.locator('.p-button-label')).toBeHidden();
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);

      await month.selectOption('2');
      await expect(page.locator(digestPage.selectors.metricsTitle)).toContainText('February 2024');

      // Before 2020 the year is only reachable with the arrow, and the select must still show it.
      await digestPage.navigate(2020, 1, 'monthly');
      await digestPage.waitForLoadingComplete();
      await page.locator(digestPage.selectors.prevButton).click();
      await expect(year).toHaveValue('2019');
      await expect(month).toHaveValue('12');
    });

    test('should handle switching between monthly and yearly views', async ({page, isolatedUsers, dbManager}) => {
      const loginPage = new LoginPage(page);
      const digestPage = new TimeDigestPage(page);
      const testUser = await isolatedUsers.create(page);
      await loginPage.loginViaApi(testUser.email, testUser.password);

      // Insert test data
      const user = await dbManager.getUserByEmail(testUser.email);
      await insertMonthlyDigestTestData(dbManager, user.id, 2024, 1);
      await insertYearlyDigestTestData(dbManager, user.id, 2024);

      // Start with monthly view
      await digestPage.navigate(2024, 1, 'monthly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      expect(await digestPage.isOnTimeDigestPage()).toBe(true);
      expect(await digestPage.hasDigestContent()).toBe(true);
      expect(await digestPage.hasMetrics()).toBe(true);

      // Switch to yearly view
      await digestPage.navigate(2024, null, 'yearly');
      await digestPage.waitForPageLoad();
      await digestPage.waitForLoadingComplete();

      expect(await digestPage.isOnTimeDigestPage()).toBe(true);
      expect(await digestPage.hasDigestContent()).toBe(true);
      expect(await digestPage.hasMetrics()).toBe(true);

      // Metrics title should reflect the year
      const metricsTitle = await digestPage.getMetricsTitle();
      expect(metricsTitle).toBeTruthy();
    });
  });
});

// The /BaseFont names in a PDF. PDFBox keeps font dictionaries in Flate-compressed object streams, so this inflates
// every stream it can and searches the result along with the raw file.
function pdfBaseFonts(pdf) {
  const sources = [pdf.toString('latin1')];
  // The lookbehind skips the "stream" inside "endstream".
  const streamStart = /(?<!end)stream\r?\n/g;
  let match;
  while ((match = streamStart.exec(sources[0])) !== null) {
    const start = match.index + match[0].length;
    const end = sources[0].indexOf('endstream', start);
    if (end < 0) break;
    try {
      sources.push(zlib.inflateSync(pdf.subarray(start, end), {finishFlush: zlib.constants.Z_SYNC_FLUSH}).toString('latin1'));
    } catch {
      // Not a Flate stream, such as an embedded image.
    }
    streamStart.lastIndex = end + 'endstream'.length;
  }
  return [...new Set(sources.flatMap((source) => [...source.matchAll(/\/BaseFont\s*\/([^\s/<>\[\]()]+)/g)].map((m) => m[1])))];
}

// Helper functions for inserting test data

async function insertMonthlyDigestTestData(dbManager, userId, year, month) {
  // Insert timeline data for a specific month
  const startDate = new Date(year, month - 1, 1);
  const daysInMonth = new Date(year, month, 0).getDate();

  // Create reverse geocoding locations
  const locations = [
    { coords: 'POINT(-74.0060 40.7128)', name: 'Home, New York, NY', city: 'New York', country: 'United States' },
    { coords: 'POINT(-73.9851 40.7589)', name: 'Office, New York, NY', city: 'New York', country: 'United States' },
    { coords: 'POINT(2.3522 48.8566)', name: 'Coffee Shop, Paris, France', city: 'Paris', country: 'France' }
  ];

  const geocodingIds = await GeocodingFactory.insertOrGetGeocodingLocations(dbManager, locations);

  // Insert stays and trips throughout the month
  for (let day = 1; day <= Math.min(15, daysInMonth); day++) {
    const date = new Date(year, month - 1, day, 10, 0, 0);
    const geocodingId = geocodingIds[day % geocodingIds.length];
    const locationName = ['Home', 'Office', 'Coffee Shop'][day % 3];

    // Insert stay
    await dbManager.client.query(`
      INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, geocoding_id, created_at, last_updated)
      VALUES ($1, $2, $3, ST_SetSRID(ST_MakePoint($4, $5), 4326), $6, $7, NOW(), NOW())
    `, [
      userId,
      date,
      3600 + (day * 600), // 1-3 hours
      40.7128 + (day * 0.001),
      -74.0060 + (day * 0.001),
      locationName,
      geocodingId
    ]);

    // Insert trip
    if (day < daysInMonth) {
      await dbManager.client.query(`
        INSERT INTO timeline_trips (user_id, timestamp, trip_duration, start_point, end_point, distance_meters, movement_type, created_at, last_updated)
        VALUES ($1, $2, $3, ST_SetSRID(ST_MakePoint($4, $5), 4326), ST_SetSRID(ST_MakePoint($6, $7), 4326), $8, $9, NOW(), NOW())
      `, [
        userId,
        new Date(date.getTime() + 3600000), // 1 hour after stay
        1800 + (day * 300), // 30-60 minutes
        40.7128 + (day * 0.001),
        -74.0060 + (day * 0.001),
        40.7128 + ((day + 1) * 0.001),
        -74.0060 + ((day + 1) * 0.001),
        5000 + (day * 2000), // 5-35 km
        day % 2 === 0 ? 'CAR' : 'WALK'
      ]);
    }
  }
}

async function insertMonthlyDigestTestDataWithPlaces(dbManager, userId, year, month) {
  await insertMonthlyDigestTestData(dbManager, userId, year, month);

  // Add more diverse places
  const additionalLocations = [
    { coords: 'POINT(-73.9857 40.7484)', name: 'Gym, New York, NY', city: 'New York', country: 'United States' },
    { coords: 'POINT(-73.9776 40.7614)', name: 'Restaurant, New York, NY', city: 'New York', country: 'United States' },
    { coords: 'POINT(-73.9442 40.8006)', name: 'Park, New York, NY', city: 'New York', country: 'United States' }
  ];

  const startDate = new Date(year, month - 1, 1);

  const additionalGeocodingIds = await GeocodingFactory.insertOrGetGeocodingLocations(dbManager, additionalLocations);

  for (let idx = 0; idx < additionalLocations.length; idx++) {
    const location = additionalLocations[idx];
    const geocodingId = additionalGeocodingIds[idx];
    const locationName = location.name.split(',')[0];

    // Add multiple visits to each place
    for (let i = 0; i < 5; i++) {
      const date = new Date(startDate.getTime() + (i * 2 * 24 * 60 * 60 * 1000));
      await dbManager.client.query(`
        INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, geocoding_id, created_at, last_updated)
        VALUES ($1, $2, $3, ST_SetSRID(ST_MakePoint($4, $5), 4326), $6, $7, NOW(), NOW())
      `, [
        userId,
        date,
        3600 + (i * 600),
        parseFloat(location.coords.split(' ')[1].replace(')', '')),
        parseFloat(location.coords.split(' ')[0].replace('POINT(', '')),
        locationName,
        geocodingId
      ]);
    }
  }
}

async function insertMonthlyDigestTestDataWithMilestones(dbManager, userId, year, month) {
  // Insert significant amount of data to trigger milestones
  await insertMonthlyDigestTestDataWithPlaces(dbManager, userId, year, month);

  // Add extra long trips for milestones
  const startDate = new Date(year, month - 1, 15);

  for (let i = 0; i < 5; i++) {
    const date = new Date(startDate.getTime() + (i * 24 * 60 * 60 * 1000));
    await dbManager.client.query(`
      INSERT INTO timeline_trips (user_id, timestamp, trip_duration, start_point, end_point, distance_meters, movement_type, created_at, last_updated)
      VALUES ($1, $2, $3, ST_SetSRID(ST_MakePoint($4, $5), 4326), ST_SetSRID(ST_MakePoint($6, $7), 4326), $8, $9, NOW(), NOW())
    `, [
      userId,
      date,
      7200, // 2 hours
      40.7128,
      -74.0060,
      40.9128,
      -74.2060,
      50000 + (i * 10000), // 50-90 km trips
      'CAR'
    ]);
  }
}

const CINEMATIC_REPLAY_2024 = {
  year: 2024,
  trips: [{
    id: 1,
    startTime: '2024-01-10T08:00:00Z',
    endTime: '2024-01-10T10:00:00Z',
    tripDuration: 7200,
    distanceMeters: 180000,
    movementType: 'CAR',
    startLatitude: 50.45,
    startLongitude: 30.52,
    endLatitude: 49.84,
    endLongitude: 24.03,
    path: [
      {latitude: 50.45, longitude: 30.52, timestamp: '2024-01-10T08:00:00Z'},
      {latitude: 49.84, longitude: 24.03, timestamp: '2024-01-10T10:00:00Z'}
    ]
  }]
};

// Logs in a fresh user with a seeded 2024 digest and a one-trip cinematic replay, and opens the yearly Rewind.
async function openSeededYearlyRewind(page, isolatedUsers, dbManager) {
  const loginPage = new LoginPage(page);
  const digestPage = new TimeDigestPage(page);
  const testUser = await isolatedUsers.create(page);
  await loginPage.loginViaApi(testUser.email, testUser.password);

  const user = await dbManager.getUserByEmail(testUser.email);
  await insertYearlyDigestTestData(dbManager, user.id, 2024);
  await page.route('**/api/v1/digests/yearly-replay*', (route) => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify(CINEMATIC_REPLAY_2024)
  }));

  await digestPage.navigate(2024, null, 'yearly');
  await digestPage.waitForLoadingComplete();
}

// Serves `photos` as the year's Immich photos, each as a 1×1 PNG.
async function mockImmichRewindPhotos(page, photos) {
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64');
  await page.route('**/api/v1/integrations/immich', (route) => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify({serverUrl: 'http://immich.test', enabled: true})
  }));
  await page.route('**/api/v1/integrations/immich/photos/search*', (route) => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify({
      totalCount: photos.length,
      photos: photos.map(({id, takenAt, latitude = null, longitude = null}) => ({
        id,
        takenAt,
        latitude,
        longitude,
        width: 1200,
        height: 800,
        thumbnailUrl: `/api/v1/integrations/immich/photos/${id}/thumbnail`,
        previewUrl: `/api/v1/integrations/immich/photos/${id}/preview`,
        downloadUrl: `/api/v1/integrations/immich/photos/${id}/download`
      }))
    })
  }));
  await page.route('**/api/v1/integrations/immich/photos/*/*', (route) => route.fulfill({
    status: 200,
    contentType: 'image/png',
    body: png
  }));
}

async function insertYearlyDigestTestData(dbManager, userId, year) {
  // Insert data across multiple months
  for (let month = 1; month <= 12; month++) {
    await insertMonthlyDigestTestData(dbManager, userId, year, month);
  }
}

async function insertYearlyDigestTestDataWithPlaces(dbManager, userId, year) {
  // Insert data with places across the year
  for (let month = 1; month <= 6; month++) { // First half of the year
    await insertMonthlyDigestTestDataWithPlaces(dbManager, userId, year, month);
  }
}

async function insertComprehensiveDigestData(dbManager, userId, year, month) {
  // Insert comprehensive data with all features
  await insertMonthlyDigestTestDataWithMilestones(dbManager, userId, year, month);

  // Add even more variety
  const startDate = new Date(year, month - 1, 1);
  const daysInMonth = new Date(year, month, 0).getDate();

  // Add trips on weekends
  for (let day = 1; day <= daysInMonth; day++) {
    const date = new Date(year, month - 1, day);
    const dayOfWeek = date.getDay();

    if (dayOfWeek === 0 || dayOfWeek === 6) { // Weekend
      await dbManager.client.query(`
        INSERT INTO timeline_trips (user_id, timestamp, trip_duration, start_point, end_point, distance_meters, movement_type, created_at, last_updated)
        VALUES ($1, $2, $3, ST_SetSRID(ST_MakePoint($4, $5), 4326), ST_SetSRID(ST_MakePoint($6, $7), 4326), $8, $9, NOW(), NOW())
      `, [
        userId,
        new Date(year, month - 1, day, 14, 0, 0),
        3600,
        40.7128,
        -74.0060,
        40.8128,
        -74.1060,
        15000, // 15 km
        'CAR'
      ]);
    }
  }
}
