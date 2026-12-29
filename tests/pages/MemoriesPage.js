import {expect} from '@playwright/test';

const MEMORIES_API = '/api/v1/memories';

/** Memories page (/app/memories): the week's cards, the Hide menu, the hidden list and the week navigation. */
export class MemoriesPage {
  constructor(page) {
    this.page = page;
    this.selectors = {
      card: 'article.memory-card',
      headline: '.memory-headline',
      lead: '.memories-lead article.memory-card',
      kicker: '.memories-kicker',
      summary: '.memories-summary',
      state: '.memories-state',
      hiddenRow: '.memory-hidden-row',
      kind: '.memory-kind',
      when: '.memory-when',
      dates: '.memory-eyebrow time',
      story: '.memory-story',
      note: '.memory-note',
      places: '.memory-places li',
      badges: '.memory-badges li',
      photo: 'button.memory-photo',
      seeAllPhotos: '.memory-photos-all',
      photosFailed: '.memory-photos-failed',
      hiddenRule: '.hidden-rule',
      calendarDay: '.p-datepicker-day-cell:not(.p-datepicker-other-month) .p-datepicker-day'
    };
  }

  isEditionResponse(response) {
    return new URL(response.url()).pathname === MEMORIES_API && response.request().method() === 'GET';
  }

  /** Runs an action that loads an edition, waits until it is shown and returns it. */
  async loading(action) {
    const loaded = this.page.waitForResponse(response => this.isEditionResponse(response));
    await action();
    const response = await loaded;
    expect(response.ok()).toBe(true);
    const edition = await response.json();
    await expect(this.page.locator('.memories [role="status"] .p-progressspinner')).toHaveCount(0);
    return edition.data ?? edition;
  }

  async open(edition = null) {
    return this.loading(() => this.page.goto(edition ? `/app/memories?edition=${edition}` : '/app/memories'));
  }

  async reload() {
    await this.loading(() => this.page.reload());
  }

  heading() {
    return this.page.locator('.memories-heading h1');
  }

  cards() {
    return this.page.locator(this.selectors.card);
  }

  /** The card with this headline. */
  card(headline) {
    return this.cards().filter({has: this.page.getByRole('heading', {name: headline, exact: true})});
  }

  /** Headlines in the order shown, the large first card included. */
  headlines() {
    return this.cards().locator(this.selectors.headline);
  }

  state() {
    return this.page.locator(this.selectors.state);
  }

  in(card, part) {
    return card.locator(this.selectors[part]);
  }

  async openHideMenu(headline) {
    await this.card(headline).getByRole('button', {name: `More options for ${headline}`}).click();
    await expect(this.page.getByRole('menu')).toBeVisible();
  }

  /** Picks a Hide menu choice and waits until the rule is saved. */
  async hide(headline, choice) {
    await this.openHideMenu(headline);
    const saved = this.waitForRuleSaved();
    await this.page.getByRole('menuitem', {name: choice}).click();
    expect((await saved).status()).toBe(201);
  }

  waitForRuleSaved() {
    return this.page.waitForResponse(response => new URL(response.url()).pathname === `${MEMORIES_API}/hidden`
      && response.request().method() === 'POST');
  }

  waitForRuleRemoved() {
    return this.page.waitForResponse(response => new URL(response.url()).pathname.startsWith(`${MEMORIES_API}/hidden/`)
      && response.request().method() === 'DELETE');
  }

  hiddenRow() {
    return this.page.locator(this.selectors.hiddenRow);
  }

  dialog(title) {
    return this.page.getByRole('dialog', {name: title});
  }

  async openHiddenList() {
    await this.page.locator('.memories-header').getByRole('button', {name: 'Hidden memories'}).click();
    const dialog = this.dialog('Hidden memories');
    await expect(dialog).toBeVisible();
    return dialog;
  }

  /** Closes the hidden list; `reloads` says whether something was unhidden, which loads the edition again. */
  async closeHiddenList({reloads}) {
    const close = async () => {
      const dialog = this.dialog('Hidden memories');
      await dialog.locator('.p-dialog-footer').getByRole('button', {name: 'Close'}).click();
      await expect(dialog).toBeHidden();
    };
    await (reloads ? this.loading(close) : close());
  }

  /** Clicks a day of the month shown in a dialog's calendar. */
  async pickDay(dialog, day) {
    await dialog.locator(this.selectors.calendarDay).filter({hasText: new RegExp(`^\\s*${day}\\s*$`)}).click();
  }

  photoViewer() {
    return this.page.getByTestId('photo-viewer');
  }
}
