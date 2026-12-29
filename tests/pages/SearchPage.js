import {expect} from '@playwright/test';

const SEARCH_API = '/api/v1/timeline/search';

/** Day search page (/app/search) and the global search dialog that leads to it. */
export class SearchPage {
  constructor(page) {
    this.page = page;
    this.selectors = {
      launcherButton: 'button.gp-global-search',
      launcherInput: '.location-search--inline .p-autocomplete-input',
      launcherRow: '.location-search--inline .search-result-item',
      dayDate: 'button.search-day-date',
      evidence: 'button.search-evidence',
      chip: '.search-filter-chip button',
      filterReason: '.search-controls .p-message',
      editor: '.search-filter-form',
      dayMap: '.search-day-map'
    };
  }

  isSearchResponse(response) {
    return new URL(response.url()).pathname === SEARCH_API && response.request().method() === 'POST';
  }

  async open(query = null) {
    const loaded = this.page.waitForResponse(response => this.isSearchResponse(response));
    await this.page.goto(query ? `/app/search?q=${encodeURIComponent(JSON.stringify({version: 1, ...query}))}` : '/app/search');
    expect((await loaded).ok()).toBe(true);
  }

  /** Dates of the result days, newest first. */
  async dayDates() {
    return this.page.locator(this.selectors.dayDate).evaluateAll(buttons => buttons.map(button => button.dataset.day));
  }

  async chipLabels() {
    return this.page.locator(this.selectors.chip).allInnerTexts();
  }

  chip(label) {
    return this.page.locator(this.selectors.chip).filter({hasText: label}).first();
  }

  // ===========================================
  // GLOBAL SEARCH DIALOG
  // ===========================================

  /** Opens the dialog and waits for its open animation, after which PrimeVue moves focus once more. */
  async openLauncher() {
    await this.page.locator(this.selectors.launcherButton).click();
    const dialog = this.page.locator('.p-dialog').filter({has: this.page.locator(this.selectors.launcherInput)});
    await expect(dialog).toBeVisible();
    // A cancelled animation rejects `finished` with AbortError; finished or cancelled, it no longer moves focus.
    await dialog.evaluate(element => Promise.allSettled(element.getAnimations({subtree: true}).map(animation => animation.finished)));
    await expect(this.page.locator(this.selectors.launcherInput)).toBeFocused();
  }

  /**
   * Highlighted markers on the day map. Raster markers carry no state class in the DOM, so this asks the Leaflet
   * map itself (exposed by the isolated fixture's map debug flag) which marker icons are the highlighted variant.
   */
  async highlightedMarkerCount() {
    return this.page.evaluate(selector => {
      const host = document.querySelector(`${selector} [data-testid="map-host-raster"], ${selector} [data-testid="map-host-vector"]`);
      const map = host && window.__GP_E2E_MAPS?.[host.id];
      if (!map?.eachLayer) return null;
      let count = 0;
      map.eachLayer(layer => {
        if (String(layer.options?.icon?.options?.className || '').split(/\s+/).includes('highlighted')) count++;
      });
      return count;
    }, this.selectors.dayMap);
  }

  dayCard(date) {
    return this.page.locator('.search-day').filter({has: this.page.locator(`${this.selectors.dayDate}[data-day="${date}"]`)});
  }

  /** Types into the dialog and waits for the text check, so the rows reflect this text. */
  async typeInLauncher(text) {
    const checked = this.page.waitForResponse(response => {
      const url = new URL(response.url());
      return url.pathname === `${SEARCH_API}/text-match` && url.searchParams.get('text') === text;
    });
    await this.page.locator(this.selectors.launcherInput).fill(text);
    expect((await checked).ok()).toBe(true);
  }

  /** A row of the "Find days" section (findDays) or the "Go to" section. */
  launcherRow(text, {section = 'findDays'} = {}) {
    const rows = this.page.locator(this.selectors.launcherRow);
    const inSection = section === 'findDays'
      ? rows.and(this.page.locator('[data-result-type="findDays"]'))
      : rows.and(this.page.locator(':not([data-result-type="findDays"])'));
    return inSection.filter({hasText: text});
  }

  async chooseLauncherRow(text, options) {
    const loaded = this.page.waitForResponse(response => this.isSearchResponse(response));
    await this.launcherRow(text, options).first().click();
    await expect(this.page).toHaveURL(/\/app\/search\?q=/);
    expect((await loaded).ok()).toBe(true);
  }
}
