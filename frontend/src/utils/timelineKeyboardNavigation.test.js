import { afterEach, describe, expect, it } from 'vitest'
import { isTimelineNavigationKeyEvent } from './timelineKeyboardNavigation'

const keyOn = (target, key, init = {}) => {
  const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...init })
  Object.defineProperty(event, 'target', { value: target })
  return event
}

describe('isTimelineNavigationKeyEvent', () => {
  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('accepts plain arrows on the page', () => {
    expect(isTimelineNavigationKeyEvent(keyOn(document.body, 'ArrowLeft'))).toBe(true)
    expect(isTimelineNavigationKeyEvent(keyOn(document.body, 'ArrowRight'))).toBe(true)
  })

  it('ignores other keys and modified arrows', () => {
    expect(isTimelineNavigationKeyEvent(keyOn(document.body, 'ArrowUp'))).toBe(false)
    expect(isTimelineNavigationKeyEvent(keyOn(document.body, 'ArrowLeft', { altKey: true }))).toBe(false)
    expect(isTimelineNavigationKeyEvent(keyOn(document.body, 'ArrowRight', { metaKey: true }))).toBe(false)
  })

  it('leaves arrows to fields, the map and open dialogs', () => {
    const input = document.createElement('input')
    const map = document.createElement('div')
    map.className = 'maplibregl-canvas-container'
    const canvas = document.createElement('canvas')
    map.appendChild(canvas)
    document.body.append(input, map)

    expect(isTimelineNavigationKeyEvent(keyOn(input, 'ArrowLeft'))).toBe(false)
    expect(isTimelineNavigationKeyEvent(keyOn(canvas, 'ArrowLeft'))).toBe(false)

    const mask = document.createElement('div')
    mask.className = 'p-dialog-mask'
    document.body.appendChild(mask)
    expect(isTimelineNavigationKeyEvent(keyOn(document.body, 'ArrowLeft'))).toBe(false)
  })
})
