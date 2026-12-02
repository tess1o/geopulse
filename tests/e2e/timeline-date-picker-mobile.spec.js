import { test, expect } from '../fixtures/isolated-fixture.js';
import { TimelinePage } from '../pages/TimelinePage.js';
import * as TimelineTestData from '../utils/timeline-test-data.js';
import { buildManagedUser as createTimelineUser } from '../utils/isolated-user-helper.js';

// #707: on phones the timeline sheet covered the navbar date picker's calendar and its preset dropdown, so taps meant
// for them landed on the sheet. The sheet is expanded first so it lies under the whole calendar, and every step taps:
// Playwright refuses a tap whose target is covered by another element.
test.describe('Timeline date picker on a phone', () => {
  const seededRange = { startDate: new Date('2025-09-21'), endDate: new Date('2025-09-21') };

  const openWithExpandedSheet = async (page, dbManager, isolatedUsers) => {
    const timelinePage = new TimelinePage(page);
    await timelinePage.setupTimelineWithData(
      dbManager,
      async (db, userId) => {
        await TimelineTestData.insertRegularStaysTestData(db, userId);
        await TimelineTestData.insertRegularTripsTestData(db, userId);
        return [];
      },
      createTimelineUser(isolatedUsers),
      seededRange
    );
    await timelinePage.waitForTimelineContent();

    const sheet = page.locator('.timeline-split-side-pane').first();
    for (let taps = 0; taps < 3 && !await sheet.evaluate((el) => el.classList.contains('timeline-sheet--expanded')); taps++) {
      await page.locator('.timeline-sheet-toggle-button').first().tap();
    }
    await expect(sheet).toHaveClass(/timeline-sheet--expanded/);

    await page.locator('.gp-navbar-datepicker .p-datepicker-input').tap();
    const panel = page.locator('.p-datepicker-panel:visible');
    await expect(panel).toBeVisible();

    // The calendar must actually overlap the sheet, or this test proves nothing about their stacking.
    const panelBox = await panel.boundingBox();
    const sheetBox = await sheet.boundingBox();
    expect(panelBox.y + panelBox.height).toBeGreaterThan(sheetBox.y);

    return panel;
  };

  const urlRange = (page) => {
    const params = new URL(page.url()).searchParams;
    return { start: params.get('start'), end: params.get('end') };
  };

  test('picks a start and an end date over the expanded timeline sheet', async ({ page, dbManager, isolatedUsers }) => {
    const panel = await openWithExpandedSheet(page, dbManager, isolatedUsers);
    const day = (number) => panel
      .locator('.p-datepicker-day-view td:not(.p-datepicker-other-month) .p-datepicker-day')
      .filter({ hasText: new RegExp(`^\\s*${number}\\s*$`) });

    await day(10).tap();
    await day(20).tap();

    await expect.poll(() => urlRange(page)).toEqual({ start: '2025-09-10', end: '2025-09-20' });
  });

  test('applies a preset over the expanded timeline sheet', async ({ page, dbManager, isolatedUsers }) => {
    const panel = await openWithExpandedSheet(page, dbManager, isolatedUsers);

    await panel.locator('.preset-select').tap();
    await page.getByRole('option', { name: 'Last 7 days', exact: true }).tap();

    await expect(panel.locator('.preset-select')).toContainText('Last 7 days');
    await expect.poll(() => urlRange(page)).not.toEqual({ start: '2025-09-21', end: '2025-09-21' });
    // "Last 7 days" runs from seven days ago through today (useTimezone.getLastWeekRange).
    const { start, end } = urlRange(page);
    expect((Date.parse(end) - Date.parse(start)) / 86_400_000).toBe(7);
  });
});
