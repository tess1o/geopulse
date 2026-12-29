import { mount } from '@vue/test-utils'
import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { nextTick } from 'vue'
import TimelineSplitLayout from './TimelineSplitLayout.vue'

const setMatchMedia = (matches) => {
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    value: vi.fn().mockImplementation((query) => ({
      matches,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn()
    }))
  })
}

const createPointerEvent = (type, { clientY, pointerType = 'touch', button = 0 } = {}) => {
  const event = new Event(type, { bubbles: true, cancelable: true })
  Object.defineProperty(event, 'clientY', {
    configurable: true,
    value: clientY
  })
  Object.defineProperty(event, 'pointerType', {
    configurable: true,
    value: pointerType
  })
  Object.defineProperty(event, 'button', {
    configurable: true,
    value: button
  })
  return event
}

describe('TimelineSplitLayout', () => {
  beforeEach(() => {
    Object.defineProperty(window, 'innerHeight', {
      configurable: true,
      value: 800
    })
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('reopens a collapsed sheet for new results on a phone only', async () => {
    setMatchMedia(true)
    const wrapper = mount(TimelineSplitLayout, { slots: { map: '<div>Map</div>', side: '<div>List</div>' } })
    expect(wrapper.vm.collapseForMobileSelection()).toBe(true)
    await nextTick()
    expect(wrapper.get('.timeline-sheet-toggle-button').attributes('aria-expanded')).toBe('false')
    wrapper.vm.expandForMobileResults()
    await nextTick()
    expect(wrapper.get('.timeline-sheet-toggle-button').attributes('aria-expanded')).toBe('true')

    setMatchMedia(false)
    const desktop = mount(TimelineSplitLayout, { slots: { map: '<div>Map</div>', side: '<div>List</div>' } })
    expect(desktop.vm.collapseForMobileSelection()).toBe(false)
  })

  it('cycles between expanded and collapsed labels on desktop', async () => {
    setMatchMedia(false)
    const wrapper = mount(TimelineSplitLayout, {
      slots: {
        map: '<div>Map</div>',
        side: '<div>Timeline content</div>'
      }
    })

    expect(wrapper.text()).toContain('Movement Timeline')

    await wrapper.find('.timeline-sheet-toggle-button').trigger('click')
    await nextTick()

    expect(wrapper.text()).toContain('Timeline')
    expect(wrapper.find('.timeline-split-main').classes()).toContain('timeline-main--sheet-collapsed')
    expect(wrapper.emitted('layout-resize')).toBeTruthy()
  })

  it('renders side slot content directly inside the side pane', () => {
    setMatchMedia(false)
    const wrapper = mount(TimelineSplitLayout, {
      slots: {
        map: '<div>Map</div>',
        side: '<section class="timeline-container">Timeline content</section>'
      }
    })

    const pane = wrapper.find('.timeline-split-side-pane').element
    const directTimelineChild = Array.from(pane.children)
      .some((child) => child.classList.contains('timeline-container'))

    expect(directTimelineChild).toBe(true)
  })

  it('settles mobile drag to the nearest sheet state', async () => {
    setMatchMedia(true)
    const wrapper = mount(TimelineSplitLayout, {
      slots: {
        map: '<div>Map</div>',
        side: '<div>Timeline content</div>'
      },
      attachTo: document.body
    })

    vi.spyOn(wrapper.find('.timeline-split-side-pane').element, 'getBoundingClientRect')
      .mockReturnValue({
        width: 360,
        height: 400,
        top: 400,
        right: 360,
        bottom: 800,
        left: 0,
        x: 0,
        y: 400,
        toJSON: () => {}
      })

    wrapper.find('.timeline-sheet-handle').element.dispatchEvent(createPointerEvent('pointerdown', {
      clientY: 200
    }))
    window.dispatchEvent(createPointerEvent('pointermove', { clientY: 760 }))
    window.dispatchEvent(createPointerEvent('pointerup', { clientY: 760 }))
    await nextTick()

    expect(wrapper.find('.timeline-split-side-pane').classes()).toContain('timeline-sheet--compact')
    expect(wrapper.text()).toContain('Timeline')

    wrapper.unmount()
  })

  it('expands collapsed mobile sheet when tapping the handle', async () => {
    setMatchMedia(true)
    const wrapper = mount(TimelineSplitLayout, {
      props: {
        initialState: 'collapsed'
      },
      slots: {
        map: '<div>Map</div>',
        side: '<div>Timeline content</div>'
      },
      attachTo: document.body
    })

    const sidePane = wrapper.find('.timeline-split-side-pane')
    expect(sidePane.classes()).toContain('timeline-sheet--compact')

    wrapper.find('.timeline-sheet-handle').element.dispatchEvent(createPointerEvent('pointerdown', {
      clientY: 760
    }))
    window.dispatchEvent(createPointerEvent('pointerup', { clientY: 760 }))
    await nextTick()

    expect(sidePane.classes()).toContain('timeline-sheet--half')
    expect(sidePane.classes()).not.toContain('timeline-sheet--compact')
    expect(wrapper.emitted('layout-resize')).toBeTruthy()

    wrapper.unmount()
  })

  it('names the next sheet state on the phone toggle as it steps through the heights', async () => {
    setMatchMedia(true)
    const wrapper = mount(TimelineSplitLayout, {
      slots: { map: '<div>Map</div>', side: '<div>Timeline content</div>' }
    })

    const toggle = () => wrapper.find('.timeline-sheet-toggle-button')
    expect(toggle().attributes('aria-label')).toBe('Show list')
    await toggle().trigger('click')
    expect(wrapper.find('.timeline-sheet--expanded').exists()).toBe(true)
    expect(toggle().attributes('aria-label')).toBe('Show map')
    await toggle().trigger('click')
    expect(wrapper.find('.timeline-sheet--collapsed').exists()).toBe(true)
    expect(toggle().attributes('aria-expanded')).toBe('false')
    expect(toggle().attributes('aria-label')).toBe('Show map and list')
  })

  it('restores the list scroll after the sheet was folded away for the map', async () => {
    setMatchMedia(true)
    const wrapper = mount(TimelineSplitLayout, {
      slots: { map: '<div>Map</div>', side: '<div class="timeline-content">Timeline content</div>' }
    })

    const list = wrapper.find('.timeline-content').element
    list.scrollTop = 240
    wrapper.vm.setSheetState('collapsed')
    await nextTick()
    list.scrollTop = 0
    wrapper.vm.setSheetState('half')
    await nextTick()
    await nextTick()

    expect(list.scrollTop).toBe(240)
  })

  it('disables the next button when the range cannot move forward', () => {
    setMatchMedia(false)
    const wrapper = mount(TimelineSplitLayout, {
      props: { showDateNavigation: true, dateLabel: 'Thursday, December 10, 2026', canNavigateNext: false },
      slots: { map: '<div>Map</div>', side: '<div>Timeline content</div>' }
    })

    const [previous, next] = wrapper.findAll('.timeline-sheet-date-nav-button')
    expect(previous.attributes('disabled')).toBeUndefined()
    expect(next.attributes('disabled')).toBeDefined()
  })

  it('resizes the desktop pane from the keyboard and remembers the width', async () => {
    setMatchMedia(false)
    window.localStorage.removeItem('gp.timeline.sideWidth')
    const wrapper = mount(TimelineSplitLayout, {
      props: { resizable: true },
      slots: { map: '<div>Map</div>', side: '<div>Timeline content</div>' }
    })
    vi.spyOn(wrapper.find('.timeline-split-layout').element, 'getBoundingClientRect').mockReturnValue({ width: 1400, right: 1400 })

    const resizer = wrapper.find('[role="separator"]')
    await resizer.trigger('keydown', { key: 'Home' })

    expect(wrapper.find('.timeline-split-layout').attributes('style')).toContain('--timeline-split-side-width: 760px')
    expect(window.localStorage.getItem('gp.timeline.sideWidth')).toBe('760')
  })

  it('puts the pane before the map, resizing from its other edge and remembering its own width', async () => {
    setMatchMedia(false)
    window.localStorage.removeItem('gp.timeline.sideWidth')
    const wrapper = mount(TimelineSplitLayout, {
      props: { resizable: true, sideStart: true, widthStorageKey: 'gp.test.sideWidth' },
      slots: { map: '<div>Map</div>', side: '<div>List</div>' }
    })
    // Reading and focus order follow what is on screen.
    expect(wrapper.text().indexOf('List')).toBeLessThan(wrapper.text().indexOf('Map'))
    const layout = wrapper.get('.timeline-split-layout')
    vi.spyOn(layout.element, 'getBoundingClientRect').mockReturnValue({ width: 1400, left: 100, right: 1500 })
    const resizer = wrapper.get('[role="separator"]')
    resizer.element.dispatchEvent(new MouseEvent('pointerdown', { button: 0 }))
    window.dispatchEvent(new MouseEvent('pointermove', { clientX: 600 }))
    await nextTick()
    expect(layout.attributes('style')).toContain('--timeline-split-side-width: 500px')
    window.dispatchEvent(new MouseEvent('pointerup'))
    await resizer.trigger('keydown', { key: 'ArrowRight' })
    expect(window.localStorage.getItem('gp.test.sideWidth')).toBe('524')
    expect(window.localStorage.getItem('gp.timeline.sideWidth')).toBeNull()
    wrapper.unmount()
  })

  it('steps the date on a horizontal swipe on phones', async () => {
    setMatchMedia(true)
    const wrapper = mount(TimelineSplitLayout, {
      props: { swipeNavigation: true, showDateNavigation: true, dateLabel: 'Thursday', canNavigateNext: true },
      slots: { map: '<div>Map</div>', side: '<div class="timeline-content">Timeline content</div>' }
    })

    const pane = wrapper.find('.timeline-split-side-pane')
    await pane.trigger('touchstart', { touches: [{ clientX: 300, clientY: 400 }] })
    await pane.trigger('touchend', { changedTouches: [{ clientX: 150, clientY: 410 }] })
    await pane.trigger('touchstart', { touches: [{ clientX: 100, clientY: 400 }] })
    await pane.trigger('touchend', { changedTouches: [{ clientX: 120, clientY: 600 }] })

    expect(wrapper.emitted('navigate-date')).toEqual([[1]])
  })
})
