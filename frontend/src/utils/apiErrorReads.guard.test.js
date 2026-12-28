import { readdirSync, readFileSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

// Guards the error reads from docs/design/frontend-api-error-reads.md. The backend problem document
// (ProblemFactory) carries `detail`, `title`, `code`, `parameters` and `violations`, never `message` or
// `error`, and most stores rethrow a normalized error with no `response` at all. A call site that reads
// those fields shows a generic fallback, an empty toast or "[object Object]" instead of the server's
// explanation; formatApiErrorDetail(error, fallback) reads both error shapes.

const SRC = resolve(dirname(fileURLToPath(import.meta.url)), '..')

const FORBIDDEN_READS = [
  { name: 'response.data.message', pattern: /response\??\.data\??\.message(?!\w)/ },
  { name: 'response.data.error', pattern: /response\??\.data\??\.error(?!\w)/ },
  { name: 'response.data.data.message', pattern: /response\??\.data\??\.data\??\.message(?!\w)/ },
  { name: 'error.toString()', pattern: /\b(error|err|e)\.toString\(\)/ }
]

const walk = (dir) => readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
  const path = join(dir, entry.name)
  if (entry.isDirectory()) return walk(path)
  return /\.(vue|js)$/.test(entry.name) && !/\.test\.js$/.test(entry.name) ? [path] : []
})

const files = walk(SRC).map((path) => ({ path: relative(SRC, path), text: readFileSync(path, 'utf8') }))

describe('API error reads', () => {
  it.each(FORBIDDEN_READS)('no source reads $name from an API error', ({ pattern }) => {
    const offenders = files.flatMap(({ path, text }) => text.split('\n')
      .map((line, index) => pattern.test(line) ? `${path}:${index + 1}: ${line.trim()}` : null)
      .filter(Boolean))

    expect(offenders).toEqual([])
  })
})
