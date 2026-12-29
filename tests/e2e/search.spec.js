import {test, expect} from '../fixtures/isolated-fixture.js';
import {TestSetupHelper} from '../utils/test-setup-helper.js';
import {buildManagedUser} from '../utils/isolated-user-helper.js';
import {SearchPage} from '../pages/SearchPage.js';
import {insertCityStay, insertNote} from '../utils/search-test-data.js';

// Day search: entry points (navbar dialog, sidebar, city page), results, the day map and the Immich-less state.
// Users get the UTC profile timezone so seeded instants fall on the dates asserted below.

const CAMBRIDGE_UK = {city: 'Cambridge', country: 'United Kingdom', latitude: 52.2053, longitude: 0.1218};
const CAMBRIDGE_US = {city: 'Cambridge', country: 'United States', latitude: 42.3736, longitude: -71.1097};
const OXFORD = {city: 'Oxford', country: 'United Kingdom', latitude: 51.752, longitude: -1.2577};

async function signIn(page, dbManager, isolatedUsers) {
  const userData = buildManagedUser(isolatedUsers, {timezone: 'UTC'});
  const {user} = await TestSetupHelper.createAndLoginUser(page, dbManager, userData, {landing: null});
  return {user, search: new SearchPage(page)};
}

test.describe('Day search', () => {
  test('finds days from the navbar search and never acts on rows of the previous text', async ({page, isolatedUsers, dbManager}) => {
    const {user, search} = await signIn(page, dbManager, isolatedUsers);
    await insertNote(dbManager, user.id, {title: 'Marmalade picnic', eventTime: '2025-03-05T12:00:00Z'});
    await insertNote(dbManager, user.id, {title: 'Quiet day', eventTime: '2025-03-06T12:00:00Z'});
    await insertCityStay(dbManager, user.id, {...CAMBRIDGE_UK, locationName: 'Kings Parade', start: '2025-03-07T10:00:00Z'});

    await page.goto('/app/dashboard');
    await search.openLauncher();
    // Focus settled on the input: plain keyboard typing lands there.
    await page.keyboard.type('Camb');
    await expect(page.locator(search.selectors.launcherInput)).toHaveValue('Camb');

    await search.typeInLauncher('Cambridge');
    // The same city is offered as a filter (Find days) and as a page (Go to).
    const asFilter = search.launcherRow('Visited: Cambridge, United Kingdom');
    const asPage = search.launcherRow('Cambridge, United Kingdom', {section: 'goTo'});
    await expect(asFilter).toHaveCount(1);
    await expect(asPage).toHaveCount(1);

    // Hold the place lookup for the new text: the Cambridge rows must be gone while it is still running.
    let release;
    let started;
    let continued;
    let lookupWasStarted = false;
    const held = new Promise(resolve => { release = resolve; });
    const lookupStarted = new Promise(resolve => { started = resolve; });
    const lookupContinued = new Promise(resolve => { continued = resolve; });
    const marmaladeLookup = url => url.pathname === '/api/v1/location-analytics/search' && url.searchParams.get('q') === 'marmalade';
    await page.route(marmaladeLookup, async route => {
      lookupWasStarted = true;
      started();
      await held;
      await route.continue();
      continued();
    });
    try {
      await page.locator(search.selectors.launcherInput).fill('marmalade');
      await lookupStarted;
      await expect(asFilter).toHaveCount(0);
      await expect(asPage).toHaveCount(0);
    } finally {
      release();
      // Unrouting while the handler still holds the request would let Playwright handle it first.
      if (lookupWasStarted) await lookupContinued;
      await page.unroute(marmaladeLookup);
    }

    await expect(search.launcherRow('Mentions: “marmalade”')).toHaveCount(1);
    await search.chooseLauncherRow('Mentions: “marmalade”');
    await expect.poll(() => search.dayDates()).toEqual(['2025-03-05']);
    await expect(page.getByRole('search').getByRole('combobox')).toHaveValue('marmalade');
  });

  test('starts no lookup when Tab leaves the search during the typing pause', async ({page, isolatedUsers, dbManager}) => {
    const {user, search} = await signIn(page, dbManager, isolatedUsers);
    await insertCityStay(dbManager, user.id, {...OXFORD, locationName: 'Radcliffe Camera', start: '2025-03-07T10:00:00Z'});
    const lookups = [];
    page.on('request', request => {
      const url = new URL(request.url());
      if (url.pathname.startsWith('/api/v1/timeline/search/text-match') || url.pathname === '/api/v1/location-analytics/search') {
        lookups.push(url.searchParams.get('text') ?? url.searchParams.get('q'));
      }
    });

    await page.goto('/app/dashboard');
    await search.openLauncher();
    await page.keyboard.type('Oxford');
    await page.keyboard.press('Tab');
    // Longer than the 250 ms typing pause, so a deferred lookup would have started by now.
    await page.waitForTimeout(800);
    expect(lookups).not.toContain('Oxford');
    await expect(page.locator(search.selectors.launcherRow)).toHaveCount(0);
  });

  test('opens from the sidebar without the timeline dates and searches by filters alone', async ({page, isolatedUsers, dbManager}) => {
    const {user, search} = await signIn(page, dbManager, isolatedUsers);
    await insertNote(dbManager, user.id, {title: 'Morning note', eventTime: '2025-04-02T08:00:00Z'});
    await insertCityStay(dbManager, user.id, {...OXFORD, locationName: 'Radcliffe Camera', start: '2025-04-03T10:00:00Z'});

    await page.goto('/app/timeline?start=2025-04-01&end=2025-04-01');
    await page.locator('button:has(.pi-bars)').click();
    const loaded = page.waitForResponse(response => search.isSearchResponse(response));
    await page.locator('nav:visible a.gp-nav-item-link')
      .filter({has: page.locator('.gp-nav-item-label', {hasText: /^\s*Search\s*$/})})
      .click();
    expect((await loaded).ok()).toBe(true);
    await expect(page).toHaveURL(/\/app\/search$/);
    await expect.poll(() => search.dayDates()).toEqual(['2025-04-03', '2025-04-02']);

    await search.chip('Note').click();
    const filtered = page.waitForResponse(response => search.isSearchResponse(response));
    await page.getByRole('button', {name: 'Apply filter'}).click();
    expect((await filtered).ok()).toBe(true);
    await expect.poll(() => search.dayDates()).toEqual(['2025-04-02']);
    expect(await search.chipLabels()).toContain('Has a note');

    await page.goBack();
    await expect.poll(() => search.dayDates()).toEqual(['2025-04-03', '2025-04-02']);
  });

  test('finds every day the city page counts, in each country with that city name', async ({page, isolatedUsers, dbManager}) => {
    const {user, search} = await signIn(page, dbManager, isolatedUsers);
    await insertCityStay(dbManager, user.id, {...CAMBRIDGE_UK, locationName: 'Kings Parade', start: '2025-05-02T10:00:00Z'});
    await insertCityStay(dbManager, user.id, {...OXFORD, locationName: 'Radcliffe Camera', start: '2025-05-03T10:00:00Z'});
    await insertCityStay(dbManager, user.id, {...CAMBRIDGE_US, locationName: 'Harvard Square', start: '2025-05-04T10:00:00Z'});

    await page.goto('/app/location-analytics/city/Cambridge');
    const loaded = page.waitForResponse(response => search.isSearchResponse(response));
    await page.getByRole('link', {name: 'Find days here'}).click();
    expect((await loaded).ok()).toBe(true);
    await expect(page).toHaveURL(/\/app\/search\?q=/);
    await expect.poll(() => search.dayDates()).toEqual(['2025-05-04', '2025-05-02']);
  });

  test('focuses the chosen stay on its day map and opens that day in the timeline', async ({page, isolatedUsers, dbManager}) => {
    const {user, search} = await signIn(page, dbManager, isolatedUsers);
    await insertCityStay(dbManager, user.id, {...OXFORD, locationName: 'Radcliffe Camera', start: '2025-06-10T09:00:00Z'});
    await insertCityStay(dbManager, user.id, {...OXFORD, latitude: 51.7541, longitude: -1.2540,
      locationName: 'Bodleian Library', start: '2025-06-09T09:00:00Z'});

    await search.open({text: 'Oxford'});
    await expect.poll(() => search.dayDates()).toEqual(['2025-06-10', '2025-06-09']);
    // The map starts with the matches of both days; picking a stay must switch it to that stay's day.
    await expect(page.locator(search.selectors.dayMap)).toBeVisible();
    await expect(page.locator('.search-day--selected')).toHaveCount(0);
    const olderDayLoaded = page.waitForResponse(response => {
      const url = new URL(response.url());
      return url.pathname === '/api/v1/timeline' && url.searchParams.get('from') === '2025-06-09T00:00:00Z';
    });
    await search.dayCard('2025-06-09').locator(search.selectors.evidence).filter({hasText: 'Bodleian Library'}).click();
    expect((await olderDayLoaded).ok()).toBe(true);
    await expect(search.dayCard('2025-06-09')).toHaveClass(/search-day--selected/);
    await expect.poll(() => search.highlightedMarkerCount()).toBe(1);

    await page.getByRole('button', {name: 'All shown days'}).click();
    await expect(page.locator('.search-day--selected')).toHaveCount(0);
    await search.dayCard('2025-06-09').locator(search.selectors.dayDate).click();
    await search.dayCard('2025-06-09').getByRole('button', {name: 'Open in Timeline'}).click();
    await expect(page).toHaveURL(/\/app\/timeline\?start=2025-06-09&end=2025-06-09/);
    await expect(page.getByText('Bodleian Library').first()).toBeVisible();
  });

  test('opens the search dialog from a phone navbar and closes it on a choice', async ({page, isolatedUsers, dbManager}) => {
    await page.setViewportSize({width: 390, height: 844});
    const {user, search} = await signIn(page, dbManager, isolatedUsers);
    await insertNote(dbManager, user.id, {title: 'Lighthouse walk', eventTime: '2025-07-01T12:00:00Z'});

    await page.goto('/app/trips');
    await search.openLauncher();
    await search.typeInLauncher('lighthouse');
    await search.chooseLauncherRow('Mentions: “lighthouse”');
    await expect(page.locator(search.selectors.launcherInput)).toHaveCount(0);
    await expect.poll(() => search.dayDates()).toEqual(['2025-07-01']);
    // The search page has its own query field, so the navbar search is hidden there.
    await expect(page.locator(search.selectors.launcherButton)).toHaveCount(0);
  });

  test('explains the photo filter without Immich and still lists days', async ({page, isolatedUsers, dbManager}) => {
    const {user, search} = await signIn(page, dbManager, isolatedUsers);
    await insertNote(dbManager, user.id, {title: 'Plain day', eventTime: '2025-08-01T12:00:00Z'});

    await search.open();
    await expect.poll(() => search.dayDates()).toEqual(['2025-08-01']);
    await expect(page.locator(search.selectors.filterReason)).toHaveCount(0);
    await search.chip('Photos').click();
    await expect(page.locator(search.selectors.editor)).toContainText('Connect Immich to search for photos.');
    await expect(page.getByRole('button', {name: 'Apply filter'})).toHaveCount(0);

    // A shared photo-text link: no days, the reason, and no "best matches" note for a search that never ran.
    await search.open({photos: {text: 'beach'}});
    await expect(page.getByText('No days match these filters.')).toBeVisible();
    expect(await search.dayDates()).toEqual([]);
    await expect(page.locator(search.selectors.filterReason)).toHaveText('Connect Immich to search for photos.');
    await expect(page.getByText('Best photo matches')).toHaveCount(0);
  });
});
