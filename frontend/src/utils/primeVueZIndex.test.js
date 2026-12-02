import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { primeVueZIndex } from './primeVueZIndex'

// Reads the source from disk: the layer values live in a <style> block, not in anything importable.
const SRC = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const splitLayoutStyles = readFileSync(resolve(SRC, 'components/timeline/TimelineSplitLayout.vue'), 'utf8')
  .match(/<style\b[^>]*>([\s\S]*?)<\/style>/)[1]

const highestZIndex = (css) => Math.max(...[...css.matchAll(/z-index:\s*(\d+)/g)].map((match) => Number(match[1])))

describe('primeVueZIndex', () => {
  // On phones the timeline sheet is positioned over the map in the root stacking context. Popups opened from the
  // navbar date picker (the calendar panel and its preset dropdown) are appended to <body>; below the sheet they
  // were hidden behind it (#707).
  it.each(['overlay', 'menu', 'modal', 'tooltip'])('puts the %s layer above the mobile timeline sheet', (layer) => {
    expect(primeVueZIndex[layer]).toBeGreaterThan(highestZIndex(splitLayoutStyles))
  })
})
