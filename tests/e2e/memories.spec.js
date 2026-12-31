import {test, expect} from '../fixtures/isolated-fixture.js';
import {MemoriesPage} from '../pages/MemoriesPage.js';
import {ImmichFactory} from '../utils/immich-factory.js';
import {buildManagedUser} from '../utils/isolated-user-helper.js';
import {LocationTimezonePlaces, seedLocationTimezoneCities} from '../utils/location-timezone-test-data.js';
import {TestSetupHelper} from '../utils/test-setup-helper.js';
import {
  addDays, BUCHA_CAFE, EDITION, editionOf, HOME, isLeapDay, MemoriesSeeder, todayUtc, yearsBefore
} from '../utils/memories-test-data.js';

// Memories: the weekly cards, their links, hiding, photos, the week navigation and the weekly notification.
// Which moments qualify, and in which timezone, is covered case by case in MemoriesEditionContractTest; when the
// notification is sent (Sunday 09:00) in MemoriesNotificationServiceTest, as it depends on the server's clock.

async function signIn(page, dbManager, isolatedUsers, {timezone = 'UTC'} = {}) {
  const userData = buildManagedUser(isolatedUsers, {timezone});
  const {user} = await TestSetupHelper.createAndLoginUser(page, dbManager, userData, {landing: null});
  return {user, seed: new MemoriesSeeder(dbManager, user.id), memories: new MemoriesPage(page)};
}

/** Photo and hide requests are matched by path, whatever their query. */
const pathIs = (path) => (url) => url.pathname === path;
const serverError = (route) => route.fulfill({
  status: 500, contentType: 'application/problem+json', body: JSON.stringify({status: 500, code: 'INTERNAL_ERROR'})
});

test.describe('Memories', () => {
  test.describe('Cards', () => {
    test('tells a journey from its facts and opens its days in the timeline', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await seed.homeAndLisbon();
      await seed.note('best pastel de nata', '2022-12-16T11:00:00Z');

      await memories.open(EDITION);
      await expect(memories.headlines()).toHaveText(['Lisbon']);
      await expect(memories.heading()).toHaveText('Week of December 14, 2025');
      await expect(page.locator(memories.selectors.summary)).toHaveText('1 memory from 2022');

      const card = page.locator(memories.selectors.lead);
      await expect(memories.in(card, 'kind')).toHaveText('Journey');
      // An older edition counts years to its own week, never "ago".
      await expect(memories.in(card, 'when')).toHaveText('3 years earlier');
      await expect(memories.in(card, 'dates')).toHaveText(/^Dec 15\s*–\s*19, 2022$/);
      await expect(memories.in(card, 'story')).toHaveText(
        /^You spent 4 nights away\. 7,000(\.0+)? km of travel recorded, mostly by plane\. 3,3\d\d(\.\d+)? km from home\.$/);
      await expect(memories.in(card, 'note')).toHaveText('“best pastel de nata”');
      await expect(memories.in(card, 'places')).toHaveText(['Hotel Lisbon']);
      await expect(memories.in(card, 'badges')).toHaveText(
        ['First recorded visit to Portugal', 'First recorded visit to Lisbon']);

      await card.getByRole('button', {name: 'Open those days'}).click();
      await expect(page).toHaveURL(url => url.pathname === '/app/timeline'
        && url.searchParams.get('start') === '2022-12-15' && url.searchParams.get('end') === '2022-12-19');
      await expect(page.getByText('Hotel Lisbon').first()).toBeVisible();
    });

    test('ranks what the user wrote or named first and shows at most five memories', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      const {home} = await seed.homeAndLisbon();
      await seed.homeInDecember([2020], {home});
      await seed.homeInDecember([2021], {home});
      await seed.stays(await seed.geocoded(BUCHA_CAFE), [{start: '2020-12-19T10:00:00Z', hours: 3}]);
      await seed.trip({start: '2021-12-17T09:00:00Z', hours: 8, from: HOME, to: HOME, km: 150, mode: 'BICYCLE'});
      await seed.note('First snow of the winter', '2023-12-16T10:00:00Z');
      const tripId = await seed.namedTrip('Carpathian winter', '2024-12-16T08:00:00Z', '2024-12-18T20:00:00Z');
      await seed.namedTrip('Cancelled ski trip', '2024-12-17T08:00:00Z', '2024-12-19T20:00:00Z', 'CANCELLED');

      await memories.open(EDITION);
      await expect(memories.headlines()).toHaveText(
        ['First snow of the winter', 'Carpathian winter', 'Lisbon', 'Bucha', 'Kyiv']);
      await expect(page.locator(memories.selectors.summary)).toHaveText('5 memories from 2020 – 2024');
      await expect(page.locator(memories.selectors.lead).locator(memories.selectors.headline)).toHaveText('First snow of the winter');
      await expect(memories.cards().locator(memories.selectors.kind)).toHaveText(
        ['Note', 'Trip', 'Journey', 'City visit', 'Long trip']);
      await expect(memories.in(memories.card('Bucha'), 'story')).toContainText('You spent 3 hours here.');
      await expect(memories.in(memories.card('Kyiv'), 'story')).toHaveText(/^One trip of 150(\.0+)? km, by bicycle\.$/);

      // A sixth memory the user named takes the place of the weakest one.
      await seed.label('Winter break', '2024-12-20T08:00:00Z', '2024-12-22T20:00:00Z');
      await memories.reload();
      await expect(memories.headlines()).toHaveText(
        ['First snow of the winter', 'Carpathian winter', 'Winter break', 'Lisbon', 'Bucha']);

      await memories.card('Winter break').getByRole('button', {name: 'Open label'}).click();
      await expect(page).toHaveURL(url => url.pathname === '/app/timeline'
        && url.searchParams.get('start') === '2024-12-20' && url.searchParams.get('end') === '2024-12-22');
      await memories.loading(() => page.goBack());
      await memories.card('Carpathian winter').getByRole('button', {name: 'Open trip'}).click();
      await expect(page).toHaveURL(new RegExp(`/app/trips/${tripId}$`));
      await expect(page.getByText('Carpathian winter').first()).toBeVisible();
    });

    test('brings back a favorite place not visited for a year, one week in four', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      // Nothing is recorded in the weeks opened below, which would be told as weeks.
      await seed.nights(await seed.favorite(HOME), '2021-01-15', '2021-04-30');
      const cafe = await seed.favorite({...HOME, name: 'Cafe Central', latitude: 50.4520, longitude: 30.5300});
      // Too few visits within 90 days to be a routine place.
      await seed.stays(cafe, ['2021-01-23', '2021-02-06', '2021-02-20', '2021-03-06', '2021-03-20']
        .map(day => ({start: `${day}T11:00:00Z`, hours: 2})));

      // Which of four weeks a place comes up in depends on the user and the place.
      const weeksWithCafe = [];
      for (const week of [EDITION, '2025-12-21', '2025-12-28', '2026-01-04']) {
        await memories.open(week);
        if (await memories.card('Cafe Central').count()) weeksWithCafe.push(week);
      }
      expect(weeksWithCafe).toHaveLength(1);

      await memories.open(weeksWithCafe[0]);
      const card = memories.card('Cafe Central');
      await expect(memories.in(card, 'kind')).toHaveText('Rediscover');
      await expect(memories.in(card, 'when')).toHaveCount(0);
      await expect(memories.in(card, 'story')).toHaveText(
        'You came here on 5 days between January 2021 and March 2021. No visit recorded since then.');
      await expect(page.locator(memories.selectors.lead)).toHaveCount(0);

      await card.getByRole('button', {name: 'View visits'}).click();
      await expect(page).toHaveURL(new RegExp(`/app/place-details/favorite/${cafe.favoriteId}$`));
      await expect(page.getByText('Cafe Central').first()).toBeVisible();
    });

    test('tells the whole week when nothing in it stands out, and hides it', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await seed.homeInDecember([2022]);
      const theatre = await seed.geocoded({...HOME, name: 'City Theatre', latitude: 50.4466, longitude: 30.5131});
      await seed.stays(theatre, [{start: '2022-12-16T10:00:00Z', hours: 2}]);

      await memories.open(EDITION);
      await expect(memories.cards()).toHaveCount(1);
      const card = memories.card('Your week 3 years earlier');
      await expect(memories.in(card, 'kind')).toHaveText('Week');
      await expect(memories.in(card, 'when')).toHaveCount(0);
      await expect(memories.in(card, 'story')).toHaveText(
        'You visited 1 place. Away from your usual places, you were longest at City Theatre: 2 hours on Friday. Up to 1 km from home.');

      await memories.hide('Your week 3 years earlier', 'Hide this memory');
      expect(await seed.hiddenRules()).toEqual([
        {kind: 'MEMORY', subject_key: 'week:2022-12-14', label: '2022-12-14/2022-12-20', date_from: null, date_to: null}
      ]);
      await memories.reload();
      await expect(memories.state()).toContainText('Your hidden memories filtered out this week');
    });

    test('dates a memory where the user was, not in the profile timezone', async ({page, isolatedUsers, dbManager}) => {
      await seedLocationTimezoneCities(dbManager);
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers, {timezone: 'Pacific/Honolulu'});
      const {lat, lon} = LocationTimezonePlaces.TOKYO_HOTEL;
      // 01:00 on Sunday 14 Dec in Tokyo is still 13 Dec, the week before, in Honolulu.
      await seed.note('Late ramen', '2022-12-13T16:00:00Z', {latitude: lat, longitude: lon});

      await memories.open(EDITION);
      const dates = memories.in(memories.card('Late ramen'), 'dates');
      await expect(dates).toHaveAttribute('datetime', '2022-12-14');
      await expect(dates).toHaveAttribute('title', 'Local dates in Asia/Tokyo');

      await memories.open('2025-12-07');
      await expect(memories.cards()).toHaveCount(0);
    });
  });

  test.describe('Weeks', () => {
    test('opens the current week from the sidebar and tells today from the rest of the week', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      const today = todayUtc();
      const week = editionOf(today);
      const yearsAgo = isLeapDay(today) ? 4 : 2;
      const otherDay = [0, 1, 2].map(days => addDays(week, days)).find(day => day !== today && !isLeapDay(day));
      await seed.note('Today back then', `${yearsBefore(today, yearsAgo)}T12:00:00Z`);
      await seed.note('Same week back then', `${yearsBefore(otherDay, 3)}T12:00:00Z`);

      await page.goto('/app/trips');
      await page.locator('button:has(.pi-bars)').click();
      await memories.loading(() => page.locator('nav:visible a.gp-nav-item-link')
        .filter({has: page.locator('.gp-nav-item-label', {hasText: /^\s*Memories\s*$/})}).click());
      await expect(page).toHaveURL(/\/app\/memories$/);

      await expect(memories.heading()).toHaveText('This week in your past');
      await expect(memories.in(memories.card('Today back then'), 'when')).toHaveText(`On this day, ${yearsAgo} years ago`);
      await expect(memories.in(memories.card('Same week back then'), 'when')).toHaveText('This week, 3 years ago');
      await expect(page.getByRole('button', {name: 'Next week'})).toHaveCount(0);
      await expect(page.getByRole('button', {name: 'This week'})).toHaveCount(0);
    });

    test('moves between weeks and back to the current one', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      const week = editionOf(todayUtc());
      await seed.note('Long ago', '2020-06-15T12:00:00Z');
      const edition = () => new URL(page.url()).searchParams.get('edition');
      const step = async (button, expected) => {
        await memories.loading(() => page.getByRole('button', {name: button, exact: true}).click());
        expect(edition()).toBe(expected);
      };

      await memories.open();
      await step('Previous week', addDays(week, -7));
      // The next week is the current one, so a separate "This week" would be the same button twice.
      await expect(page.getByRole('button', {name: 'This week', exact: true})).toHaveCount(0);
      await step('Previous week', addDays(week, -14));
      await step('Next week', addDays(week, -7));
      await step('Next week', null);
      await expect(memories.heading()).toHaveText('This week in your past');

      await memories.loading(() => page.goBack());
      expect(edition()).toBe(addDays(week, -7));
      await step('Previous week', addDays(week, -14));
      await step('This week', null);
    });

    test('goes to the week of any day picked in the calendar', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await seed.note('Old bridge', '2022-12-10T12:00:00Z');
      await seed.note('Frozen lake', '2022-12-16T12:00:00Z');

      await memories.open(EDITION);
      await expect(memories.headlines()).toHaveText(['Frozen lake']);
      await page.getByRole('button', {name: 'Choose a week'}).click();
      const dialog = memories.dialog('Go to a week');
      await expect(dialog.locator('.memories-in-week')).toHaveText(['14', '15', '16', '17', '18', '19', '20']);

      await memories.loading(() => memories.pickDay(dialog, 10));
      await expect(page).toHaveURL(/edition=2025-12-07$/);
      await expect(dialog).toBeHidden();
      await expect(memories.headlines()).toHaveText(['Old bridge']);
    });
  });

  test.describe('Nothing to show', () => {
    test('asks for history when nothing was recorded', async ({page, isolatedUsers, dbManager}) => {
      const {memories} = await signIn(page, dbManager, isolatedUsers);
      await memories.open();
      await expect(memories.state()).toContainText('Memories need recorded history');
      await expect(memories.state().getByRole('link', {name: 'Import data'})).toHaveAttribute('href', '/app/data-export-import');
      await expect(memories.state().getByRole('link', {name: 'Set up tracking'})).toHaveAttribute('href', '/app/location-sources');
      await expect(page.getByRole('button', {name: 'Previous week'})).toHaveCount(0);
      await expect(page.getByRole('button', {name: 'Choose a week'})).toHaveCount(0);
    });

    test('names the date of the first memories during the first year', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      const firstDay = addDays(todayUtc(), -60);
      await seed.note('Just started', `${firstDay}T12:00:00Z`);

      await memories.open();
      const firstMemories = isLeapDay(firstDay) ? `${Number(firstDay.slice(0, 4)) + 1}-02-28` : yearsBefore(firstDay, -1);
      const date = new Intl.DateTimeFormat('en', {day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC'})
        .format(new Date(`${firstMemories}T00:00:00Z`));
      await expect(memories.state()).toContainText(`Your first memories arrive on ${date}`);
      await expect(memories.state().getByRole('link', {name: 'Open Rewind'})).toHaveAttribute('href', '/app/rewind');
    });

    test('says so in a week in which nothing was ever recorded', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await seed.note('Another season', `${addDays(yearsBefore(editionOf(todayUtc()).replace('-02-29', '-02-28'), 2), -100)}T12:00:00Z`);
      await memories.open();
      await expect(memories.state()).toContainText('Nothing was recorded this week in earlier years');
      await expect(memories.cards()).toHaveCount(0);
      await expect(page.getByRole('button', {name: 'Previous week'})).toBeVisible();
    });

    test('shows a failed load as an error and loads again on retry', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await seed.note('Frozen lake', '2022-12-16T12:00:00Z');
      const editionRequest = pathIs('/api/v1/memories');
      await page.route(editionRequest, serverError);

      await page.goto(`/app/memories?edition=${EDITION}`);
      await expect(memories.state()).toContainText('Memories could not be loaded');
      await expect(page.getByText('Nothing was recorded')).toHaveCount(0);

      await page.unroute(editionRequest);
      await memories.loading(() => page.getByRole('button', {name: 'Try again'}).click());
      await expect(memories.headlines()).toHaveText(['Frozen lake']);
    });
  });

  test.describe('Hiding', () => {
    test('hides one memory with undo, and unhides it from the hidden list', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      const noteId = await seed.note('Frozen lake', '2022-12-16T12:00:00Z');
      await seed.note('Old bridge', '2021-12-17T12:00:00Z');

      await memories.open(EDITION);
      await expect(memories.headlines()).toHaveText(['Old bridge', 'Frozen lake']);
      await memories.hide('Frozen lake', 'Hide this memory');
      await expect(memories.headlines()).toHaveText(['Old bridge']);
      await expect(memories.hiddenRow()).toContainText('Memory hidden.');
      expect(await seed.hiddenRules()).toEqual([
        {kind: 'MEMORY', subject_key: `note:${noteId}`, label: 'Frozen lake', date_from: null, date_to: null}
      ]);

      const removed = memories.waitForRuleRemoved();
      await memories.hiddenRow().getByRole('button', {name: 'Undo'}).click();
      expect((await removed).status()).toBe(204);
      await expect(memories.headlines()).toHaveText(['Old bridge', 'Frozen lake']);
      expect(await seed.hiddenRules()).toEqual([]);

      await memories.hide('Frozen lake', 'Hide this memory');
      await memories.hide('Old bridge', 'Hide this memory');
      await memories.reload();
      await expect(memories.state()).toContainText('Your hidden memories filtered out this week');

      await memories.state().getByRole('button', {name: 'Manage hidden memories'}).click();
      const dialog = memories.dialog('Hidden memories');
      const rules = dialog.locator(memories.selectors.hiddenRule);
      await expect(rules).toHaveCount(2);
      await rules.filter({hasText: 'Frozen lake'}).getByRole('button', {name: 'Unhide'}).click();
      await expect(rules).toHaveCount(1);
      await expect(rules).toContainText('Old bridge');
      await memories.closeHiddenList({reloads: true});
      await expect(memories.headlines()).toHaveText(['Frozen lake']);
    });

    test('hides a country in every week, whatever the memory is about', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      const {home, hotel} = await seed.homeAndLisbon();
      // A second visit half a year later, in another edition.
      await seed.nights(home, '2023-05-01', '2023-06-14');
      await seed.nights(hotel, '2023-06-15', '2023-06-17');
      await seed.nights(home, '2023-06-18', '2023-08-01');
      await memories.open('2025-06-15');
      await expect(memories.card('Lisbon')).toBeVisible();

      await memories.open(EDITION);
      await memories.openHideMenu('Lisbon');
      await expect(page.getByRole('menuitem')).toHaveText([
        'Hide this memory',
        'Don’t show memories from Hotel Lisbon',
        'Don’t show memories from Lisbon',
        'Don’t show memories from Portugal',
        'Hide memories from these dates…'
      ]);
      await page.keyboard.press('Escape');
      await memories.hide('Lisbon', 'Don’t show memories from Portugal');
      expect(await seed.hiddenRules()).toEqual([
        {kind: 'COUNTRY', subject_key: 'country:Portugal', label: 'Portugal', date_from: null, date_to: null}
      ]);

      for (const week of [EDITION, '2025-06-15']) {
        await memories.open(week);
        await expect(memories.state()).toContainText('Your hidden memories filtered out this week');
        await expect(memories.cards()).toHaveCount(0);
      }

      const dialog = await memories.openHiddenList();
      await expect(dialog.locator(memories.selectors.hiddenRule)).toHaveText(/Country\s*Portugal/);
      await dialog.getByRole('button', {name: 'Unhide'}).click();
      await expect(dialog).toContainText('You have not hidden any memories.');
      await memories.closeHiddenList({reloads: true});
      await expect(memories.card('Lisbon')).toBeVisible();
    });

    test('hides every memory overlapping the dates picked in the dialog', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await seed.homeAndLisbon();
      await seed.note('Back at the office', '2022-12-20T12:00:00Z');
      await seed.note('First snow of the winter', '2023-12-16T10:00:00Z');

      await memories.open(EDITION);
      await expect(memories.cards()).toHaveCount(3);
      await memories.openHideMenu('Lisbon');
      await page.getByRole('menuitem', {name: 'Hide memories from these dates…'}).click();
      const dialog = memories.dialog('Hide memories from these dates');
      // Prefilled with the journey, 15–19 Dec 2022.
      await expect(dialog.locator('.p-datepicker-day-selected').first()).toHaveText('15');
      await expect(dialog.locator('.p-datepicker-day-selected').last()).toHaveText('19');

      // Changed to the 18th–20th: that still overlaps the journey and also takes the note of the 20th.
      await memories.pickDay(dialog, 18);
      await expect(dialog.getByRole('button', {name: 'Hide', exact: true})).toBeDisabled();
      await memories.pickDay(dialog, 20);
      const saved = memories.waitForRuleSaved();
      await dialog.getByRole('button', {name: 'Hide', exact: true}).click();
      expect((await saved).status()).toBe(201);
      await expect(memories.card('Lisbon')).toHaveCount(0);
      expect(await seed.hiddenRules()).toEqual([expect.objectContaining({
        kind: 'DATES', subject_key: 'dates:2022-12-18/2022-12-20', date_from: '2022-12-18', date_to: '2022-12-20'
      })]);

      await memories.reload();
      await expect(memories.headlines()).toHaveText(['First snow of the winter']);
    });

    test('puts the card back when the rule cannot be saved', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await seed.note('Frozen lake', '2022-12-16T12:00:00Z');
      await memories.open(EDITION);
      await page.route(pathIs('/api/v1/memories/hidden'), serverError);

      await memories.openHideMenu('Frozen lake');
      await page.getByRole('menuitem', {name: 'Hide this memory'}).click();
      await expect(page.locator('.p-toast-message-error')).toContainText('The memory could not be hidden');
      await expect(memories.headlines()).toHaveText(['Frozen lake']);
      await expect(memories.hiddenRow()).toHaveCount(0);
      expect(await seed.hiddenRules()).toEqual([]);
    });
  });

  test.describe('Photos', () => {
    // The fake Immich gives each daytime coffee stay photos with a 55% chance, so a dozen stays always have some.
    async function journeyWithPhotos(dbManager, seed, userId) {
      await seed.homeInDecember([2022], {except: day => day >= '2022-12-14' && day <= '2022-12-25'});
      const cafe = await seed.geocoded({name: 'Lisbon Coffee Corner', city: 'Lisbon', country: 'Portugal', latitude: 38.7100, longitude: -9.1400});
      await seed.nights(cafe, '2022-12-14', '2022-12-25');
      await seed.stays(cafe, Array.from({length: 12}, (_, day) => ({start: `${addDays('2022-12-15', day)}T11:00:00Z`, hours: 3})));
      await ImmichFactory.configure(dbManager, userId);
    }

    test('shows a journey\'s photos and opens one, or all of them, in the viewer', async ({page, isolatedUsers, dbManager}) => {
      const {user, seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await journeyWithPhotos(dbManager, seed, user.id);
      const {cards: [{photoWindow}]} = await memories.open(EDITION);
      // From the journey only: the last night at home before it can have photos too.
      const all = await ImmichFactory.searchPhotos(page, {from: photoWindow.start, to: photoWindow.end});
      expect(all.length).toBeGreaterThan(0);

      const card = memories.card('Lisbon');
      const photos = memories.in(card, 'photo');
      await expect(photos).toHaveCount(Math.min(all.length, 6));
      await expect.poll(() => photos.locator('img').evaluateAll(images => images.length > 0
        && images.every(image => image.complete && image.naturalWidth > 0))).toBe(true);

      await photos.first().click();
      const viewer = memories.photoViewer();
      const mainPhoto = viewer.locator('img.main-photo');
      await expect(mainPhoto).toBeVisible();
      const byTime = [...all].sort((first, second) => first.takenAt.localeCompare(second.takenAt));
      await expect(mainPhoto).toHaveAttribute('alt', byTime[0].originalFileName);
      await page.getByTestId('photo-viewer-close').click();
      await expect(viewer).toHaveCount(0);

      await memories.in(card, 'seeAllPhotos').click();
      await expect(mainPhoto).toBeVisible();
      await expect(mainPhoto).toHaveAttribute('alt', byTime[0].originalFileName);
      if (all.length > 1) await expect(viewer.locator('.photo-counter')).toHaveText(new RegExp(`\\b${all.length}\\b`));
    });

    test('keeps the card when its photos fail and loads them on retry', async ({page, isolatedUsers, dbManager}) => {
      const {user, seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await journeyWithPhotos(dbManager, seed, user.id);
      const photoRequest = pathIs('/api/v1/memories/photos');
      await page.route(photoRequest, serverError);

      await memories.open(EDITION);
      const card = memories.card('Lisbon');
      await expect(memories.in(card, 'photosFailed')).toContainText('Photos could not be loaded');
      await expect(memories.in(card, 'story')).toContainText('You spent 12 nights away.');

      await page.unroute(photoRequest);
      await card.getByRole('button', {name: 'Retry'}).click();
      await expect(memories.in(card, 'photo').first()).toBeVisible();
      await expect(memories.in(card, 'photosFailed')).toHaveCount(0);
    });

    test('shows no photo row without Immich', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await seed.note('Frozen lake', '2022-12-16T12:00:00Z');
      const asked = page.waitForResponse(response => new URL(response.url()).pathname === '/api/v1/memories/photos');
      await memories.open(EDITION);
      expect((await asked).ok()).toBe(true);
      const card = memories.card('Frozen lake');
      await expect(card.locator('.memory-photos')).toBeHidden();
      await expect(memories.in(card, 'photo')).toHaveCount(0);
      await expect(memories.in(card, 'photosFailed')).toHaveCount(0);
    });
  });

  test.describe('Weekly notification', () => {
    test('is turned on from the page, which then stops offering it', async ({page, isolatedUsers, dbManager}) => {
      const {user, memories} = await signIn(page, dbManager, isolatedUsers);
      const savedPreferences = async () => (await dbManager.client.query(
        'SELECT notification_preferences AS preferences FROM users WHERE id = $1', [user.id])).rows[0].preferences;

      await memories.open();
      // The form fills in from the saved preferences; a click before that would be overwritten.
      const formLoaded = page.waitForResponse(response => response.url().includes('/notifications/preferences'));
      await page.getByRole('link', {name: 'Get these every Sunday'}).click();
      await formLoaded;
      await expect(page).toHaveURL(url => url.pathname === '/app/profile' && url.searchParams.get('tab') === 'notifications');
      const toggle = page.getByRole('switch', {name: 'Notify when memories are ready'});
      await expect(toggle).toBeInViewport();
      await expect(toggle).not.toBeChecked();
      await toggle.click();
      await expect(page.getByRole('group', {name: 'Memories delivery'})).toBeVisible();
      await page.getByRole('button', {name: 'Save changes'}).click();
      await expect.poll(savedPreferences).toMatchObject({memoriesEnabled: true, memories: {inAppEnabled: true, appriseEnabled: false}});

      const preferencesLoaded = page.waitForResponse(response => response.url().includes('/notifications/preferences'));
      await memories.open();
      await preferencesLoaded;
      await expect(memories.state()).toBeVisible();
      await expect(page.getByRole('link', {name: 'Get these every Sunday'})).toHaveCount(0);
    });

    test('opens its own edition from the bell', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await seed.note('Frozen lake', '2022-12-16T12:00:00Z');
      await seed.readyNotification({editionDate: EDITION, count: 1});

      await page.goto('/app/trips');
      await page.locator('.gp-bell-trigger:visible').click();
      const item = page.locator('.gp-notification-item');
      await expect(item).toContainText('You have 1 memory this week');
      await expect(item).toContainText('Moments from this week in earlier years are ready.');
      await memories.loading(() => item.getByRole('button', {name: 'Open Memories'}).click());
      await expect(page).toHaveURL(new RegExp(`/app/memories\\?edition=${EDITION}$`));
      await expect(memories.headlines()).toHaveText(['Frozen lake']);
    });

    test('is worded in the reader\'s language, like the page', async ({page, isolatedUsers, dbManager}) => {
      const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
      await seed.setLanguage('de');
      await seed.homeAndLisbon();
      // Stored in English for messages sent outside GeoPulse.
      await seed.readyNotification({editionDate: EDITION, count: 3});

      await page.goto('/app/notifications');
      const list = page.locator('.notifications-page');
      await expect(list).toContainText('Du hast diese Woche 3 Erinnerungen');
      await expect(list).toContainText('Momente aus dieser Woche in früheren Jahren sind bereit.');
      await expect(list).not.toContainText('You have 3 memories');

      await memories.open(EDITION);
      const card = memories.card('Lisbon');
      await expect(memories.in(card, 'when')).toHaveText('3 Jahre früher');
      await expect(memories.in(card, 'story')).toContainText('Du warst 4 Nächte unterwegs.');
    });
  });

  test('fits a phone in one column, with a full-width main action and a working Hide menu', async ({page, isolatedUsers, dbManager}) => {
    await page.setViewportSize({width: 390, height: 844});
    const {seed, memories} = await signIn(page, dbManager, isolatedUsers);
    await seed.homeAndLisbon();
    await seed.note('First snow of the winter', '2023-12-16T10:00:00Z');
    await seed.namedTrip('Carpathian winter with a rather long name to wrap', '2024-12-16T08:00:00Z', '2024-12-18T20:00:00Z');

    await memories.open(EDITION);
    await expect(memories.cards()).toHaveCount(3);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
    const boxes = await memories.cards().evaluateAll(cards => cards.map(card => {
      const {left, right} = card.getBoundingClientRect();
      return {left: Math.round(left), right: Math.round(right)};
    }));
    // One column: every card has the same edges, inside the screen.
    expect(new Set(boxes.map(({left, right}) => `${left}-${right}`)).size).toBe(1);
    expect(boxes[0].left).toBeGreaterThanOrEqual(0);
    expect(boxes[0].right).toBeLessThanOrEqual(390);
    const lead = page.locator(memories.selectors.lead);
    const action = await lead.locator('.memory-actions button').boundingBox();
    const footer = await lead.locator('.memory-actions').boundingBox();
    expect(Math.abs(action.width - footer.width)).toBeLessThanOrEqual(1);

    await memories.hide('Lisbon', 'Hide this memory');
    await expect(memories.card('Lisbon')).toHaveCount(0);
    await memories.hiddenRow().getByRole('button', {name: 'Undo'}).click();
    await expect(memories.card('Lisbon')).toBeVisible();
  });
});
