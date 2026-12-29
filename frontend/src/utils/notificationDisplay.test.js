import { describe, expect, it } from 'vitest'
import { resolveNotificationDisplay } from './notificationDisplay'

describe('resolveNotificationDisplay', () => {
  it('words a Memories notification in the reader’s language, not the stored English text', () => {
    const display = resolveNotificationDisplay({
      source: 'MEMORIES',
      type: 'MEMORIES_READY',
      title: 'You have 3 memories this week',
      message: 'Open GeoPulse to see them.',
      metadata: { count: 3, editionDate: '2026-12-13', targetRoute: '/app/memories?edition=2026-12-13' }
    })

    expect(display.title).toBe('You have 3 memories this week')
    expect(display.message).toBe('Moments from this week in earlier years are ready.')
    expect(display.route).toBe('/app/memories?edition=2026-12-13')
    expect(display.actionLabel).toBe('Open Memories')
    expect(resolveNotificationDisplay({ type: 'MEMORIES_READY', metadata: { count: 1 } }).title)
      .toBe('You have 1 memory this week')
  })

  it('keeps the stored message of other notifications', () => {
    const display = resolveNotificationDisplay({ source: 'REWIND', type: 'REWIND_READY', title: 'Your March Rewind is ready', message: 'Explore it.' })

    expect(display.title).toBe('Your March Rewind is ready')
    expect(display.message).toBe('Explore it.')
  })
})
