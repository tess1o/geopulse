import { AttributionControl } from 'maplibre-gl'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setupMobileAttribution } from './mobileMapChrome'
import { readFileSync } from 'node:fs'

const mapLibreCss = readFileSync('node_modules/maplibre-gl/dist/maplibre-gl.css', 'utf8')
const mobileChromeCss = readFileSync('src/maps/shared/styles/mobileMapChrome.css', 'utf8')

describe('mobile attribution', () => {
  let cleanup
  let control
  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('matchMedia', () => ({ matches: true }))
  })
  afterEach(() => {
    cleanup?.()
    control?.onRemove()
    vi.clearAllTimers()
    vi.useRealTimers()
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  const createAttribution = () => {
    const container = document.createElement('div')
    container.className = 'base-map'
    document.body.append(container)
    const map = {
      getContainer: () => container,
      getCanvasContainer: () => container,
      on: vi.fn(),
      off: vi.fn(),
      _getUIString: () => 'Toggle attribution',
      style: {
        stylesheet: {},
        tileManagers: {
          provider: { used: true, getSource: () => ({ attribution: '© <a href="https://example.com/credits">Provider credits</a>' }) }
        }
      }
    }
    control = new AttributionControl({ compact: true })
    const panel = control.onAdd(map)
    container.append(panel)
    cleanup = setupMobileAttribution(map, 'Toggle map attribution')
    return { container, panel, button: panel.querySelector('summary') }
  }

  it('paints one native 24px attribution icon instead of tiling it over the touch target', () => {
    const style = document.createElement('style')
    // jsdom does not evaluate media queries; apply the phone rules for this style regression.
    style.textContent = mapLibreCss + mobileChromeCss.slice(mobileChromeCss.indexOf('{') + 1, mobileChromeCss.lastIndexOf('}'))
    document.body.append(style)
    const { container, panel, button } = createAttribution()
    container.dispatchEvent(new Event('pointerdown'))
    expect(panel.classList.contains('maplibregl-compact-show')).toBe(false)
    const face = getComputedStyle(button)
    expect(face.width).toBe('24px')
    expect(face.height).toBe('24px')
    expect(face.backgroundRepeat).toBe('no-repeat')
    expect(face.backgroundSize).toBe('24px 24px')
    expect(face.borderRadius).toBe('12px')
    const hitArea = [...style.sheet.cssRules].find((rule) => rule.selectorText?.endsWith('.maplibregl-ctrl-attrib-button::after'))
    expect(hitArea.style.position).toBe('absolute')
    expect(hitArea.style.inset).toBe('-10px')
    expect(hitArea.style.background).toBe('')
  })

  it('shows full provider credits first, collapses after five seconds, and reopens through the native control', async () => {
    const { panel, button } = createAttribution()
    expect(panel.classList.contains('maplibregl-compact-show')).toBe(true)
    expect(panel.querySelector('a').getAttribute('href')).toBe('https://example.com/credits')
    expect(button.getAttribute('aria-label')).toBe('Toggle map attribution')
    await vi.advanceTimersByTimeAsync(5000)
    expect(panel.classList.contains('maplibregl-compact-show')).toBe(false)
    button.click()
    expect(panel.classList.contains('maplibregl-compact-show')).toBe(true)
    await vi.advanceTimersByTimeAsync(5000)
    expect(panel.classList.contains('maplibregl-compact-show')).toBe(true)
  })

  it.each(['pointerdown', 'wheel', 'keydown'])('collapses after the first %s map interaction', (type) => {
    const { container, panel } = createAttribution()
    container.dispatchEvent(new Event(type))
    expect(panel.classList.contains('maplibregl-compact-show')).toBe(false)
  })

  it('does not dismiss credits while their links are being used', () => {
    const { panel } = createAttribution()
    panel.querySelector('a').dispatchEvent(new Event('pointerdown', { bubbles: true }))
    expect(panel.classList.contains('maplibregl-compact-show')).toBe(true)
  })

  it('leaves desktop attribution unchanged', async () => {
    vi.stubGlobal('matchMedia', () => ({ matches: false }))
    const { panel } = createAttribution()
    await vi.advanceTimersByTimeAsync(5000)
    expect(panel.classList.contains('gp-mobile-map-attribution')).toBe(false)
    expect(panel.classList.contains('maplibregl-compact-show')).toBe(true)
  })
})
