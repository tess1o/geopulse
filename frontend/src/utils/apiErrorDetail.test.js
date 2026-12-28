import { AxiosError } from 'axios'
import { describe, expect, it } from 'vitest'
import {
  formatApiErrorDetail,
  formatViolationField,
  hasErrorReference,
  normalizeApiError,
  productionErrorContext,
  withErrorReference
} from './apiErrorDetail'

describe('apiErrorDetail', () => {
  it('formats nested violation field names for display', () => {
    expect(formatViolationField('create.request.displayName')).toBe('Display Name')
    expect(formatViolationField('update.request.delayMs')).toBe('Delay milliseconds')
  })

  it('extracts bean validation violations from API responses', () => {
    const error = {
      response: {
        data: {
          violations: [
            {
              field: 'create.request.name',
              message: 'Provider name must use lowercase letters, numbers, and hyphens'
            }
          ]
        }
      }
    }

    expect(formatApiErrorDetail(error, 'Fallback')).toBe(
      'Name: Provider name must use lowercase letters, numbers, and hyphens'
    )
  })

  it('resolves a localizable violation descriptor through its fallback', () => {
    const error = {
      response: {
        data: {
          violations: [
            {
              field: 'size.request.password',
              code: 'SIZE',
              parameters: { min: 3, max: 128 },
              detail: {
                key: 'validation.size',
                parameters: { min: 3, max: 128 },
                fallback: 'Password must be between 3 and 128 characters'
              }
            }
          ]
        }
      }
    }

    expect(formatApiErrorDetail(error, 'Fallback')).toBe(
      'Password: Password must be between 3 and 128 characters'
    )
  })

  it('never renders a violation descriptor as an object', () => {
    const error = {
      response: {
        data: {
          violations: [{ field: 'email', detail: { key: 'validation.notBlank' } }]
        }
      }
    }

    expect(formatApiErrorDetail(error, 'Fallback')).toBe('Email: validation.notBlank')
  })

  it('prefers an explicit problem detail over the generic axios error', () => {
    const error = {
      message: 'Request failed with status code 400',
      response: {
        data: {
          detail: "Cannot delete custom provider 'local-photon' while it is the primary provider"
        }
      }
    }

    expect(formatApiErrorDetail(error, 'Fallback')).toBe(
      "Cannot delete custom provider 'local-photon' while it is the primary provider"
    )
  })

  it('falls back to the problem title when the detail is absent', () => {
    const error = {
      response: {
        data: {
          title: 'Conflict'
        }
      }
    }

    expect(formatApiErrorDetail(error, 'Fallback')).toBe('Conflict')
  })

  it('falls back to caller-provided text when no response detail exists', () => {
    expect(formatApiErrorDetail({}, 'Failed to save custom provider')).toBe('Failed to save custom provider')
  })

  it('keeps production logging context free of headers and response bodies', () => {
    const error = {
      name: 'AxiosError',
      config: { headers: { Authorization: 'Bearer secret' } },
      response: {
        status: 401,
        headers: { 'x-request-id': 'req-1' },
        data: { code: 'AUTHENTICATION_REQUIRED', errorId: 'err-1', secret: 'do-not-log' }
      }
    }

    expect(productionErrorContext(error)).toEqual({
      name: 'AxiosError',
      status: 401,
      code: 'AUTHENTICATION_REQUIRED',
      requestId: 'req-1',
      errorId: 'err-1'
    })
  })

  // An INTERNAL_ERROR carries no detail, so the problem title -- an HTTP reason phrase -- is all
  // there is to show. The reference is what makes the failure reportable.
  it('appends the support reference to a server-side failure', () => {
    const error = {
      message: 'Request failed with status code 500',
      response: {
        status: 500,
        data: {
          type: 'urn:geopulse:error:INTERNAL_ERROR',
          title: 'Internal Server Error',
          status: 500,
          code: 'INTERNAL_ERROR',
          errorId: 'e85795d5-f7bb-48c9-adc2-cafe8d249f92'
        }
      }
    }

    expect(formatApiErrorDetail(error, 'Failed to load timeline')).toBe(
      'Internal Server Error\nCheck backend logs for ID: e85795d5-f7bb-48c9-adc2-cafe8d249f92'
    )
  })

  it('leaves client-side failures free of a reference', () => {
    const error = {
      message: 'Request failed with status code 401',
      response: {
        status: 401,
        data: {
          type: 'urn:geopulse:error:INVALID_CREDENTIALS',
          title: 'Unauthorized',
          code: 'INVALID_CREDENTIALS',
          errorId: 'err-1',
          detail: 'Invalid email or password'
        }
      }
    }

    expect(formatApiErrorDetail(error, 'Fallback')).toBe('Invalid email or password')
  })

  // A proxy 500 has no problem document, so there is no reference to quote and nothing to explain the
  // failure: the caller's fallback is shown, not axios's "Request failed with status code 500".
  it('appends nothing when a server-side failure carries no reference', () => {
    const error = {
      message: 'Request failed with status code 500',
      response: { status: 500, data: '<html><body>500 Internal Server Error</body></html>' }
    }

    expect(hasErrorReference(error)).toBe(false)
    expect(formatApiErrorDetail(error, 'Failed to load timeline')).toBe('Failed to load timeline')
  })

  it('reads the reference from the response header when the body omits it', () => {
    const error = {
      response: {
        status: 503,
        headers: { 'x-error-id': 'header-err-1' },
        data: { title: 'Service Unavailable' }
      }
    }

    expect(hasErrorReference(error)).toBe(true)
    expect(withErrorReference('Service Unavailable', error)).toBe(
      'Service Unavailable\nCheck backend logs for ID: header-err-1'
    )
  })

  // The timeline store rethrows the normalized error (stores/timeline.js), which has no .response
  // at all -- so the id has to survive normalization for the reference to reach the toast.
  it('keeps the reference on an error that was already normalized', () => {
    const normalized = normalizeApiError({
      message: 'Request failed with status code 500',
      response: {
        status: 500,
        data: {
          type: 'urn:geopulse:error:INTERNAL_ERROR',
          title: 'Internal Server Error',
          status: 500,
          code: 'INTERNAL_ERROR',
          errorId: 'e85795d5-f7bb-48c9-adc2-cafe8d249f92'
        }
      }
    })

    expect(hasErrorReference(normalized)).toBe(true)
    expect(formatApiErrorDetail(normalized, 'Failed to load timeline')).toBe(
      'Internal Server Error\nCheck backend logs for ID: e85795d5-f7bb-48c9-adc2-cafe8d249f92'
    )
  })

  // Stores normalize with their own fallback before the page sees the error. Without a server
  // explanation, the page's fallback (usually translated) is what users should read -- never axios's
  // or the runtime's technical message.
  describe('failures with no server explanation', () => {
    const networkError = () => new AxiosError('Network Error', 'ERR_NETWORK', undefined, {})
    const proxyError = () => new AxiosError('Request failed with status code 500', 'ERR_BAD_RESPONSE', undefined, {},
      { status: 500, data: '<html><body>502 Bad Gateway</body></html>' })

    it.each([
      ['a network failure', networkError],
      ['a proxy error page', proxyError],
      ['a runtime error while handling the response', () => new TypeError('timeline.timelines.forEach is not a function')]
    ])('shows the fallback for %s', (_name, makeError) => {
      expect(formatApiErrorDetail(makeError(), 'Could not load timelines')).toBe('Could not load timelines')
      expect(normalizeApiError(makeError(), 'Failed to load timelines').detail).toBe('Failed to load timelines')
    })

    it('prefers the page fallback over the store fallback once normalized', () => {
      const normalized = normalizeApiError(networkError(), 'Failed to load timelines')

      expect(formatApiErrorDetail(normalized, 'Could not load timelines')).toBe('Could not load timelines')
      expect(formatApiErrorDetail(normalized)).toBe('Failed to load timelines')
    })

    it('still prefers the server detail over the page fallback once normalized', () => {
      const normalized = normalizeApiError(new AxiosError('Request failed with status code 409', 'ERR_BAD_REQUEST',
        undefined, {}, { status: 409, data: { status: 409, title: 'Conflict', detail: 'The label overlaps another' } }),
      'Failed to save')

      expect(formatApiErrorDetail(normalized, 'Could not save')).toBe('The label overlaps another')
    })

    it('keeps the message of an error the app threw on purpose', () => {
      const deliberate = () => new Error('There is no trip-type correction to undo.')

      expect(formatApiErrorDetail(deliberate(), 'Could not reset')).toBe('There is no trip-type correction to undo.')
      expect(formatApiErrorDetail(normalizeApiError(deliberate(), 'Failed to reset'), 'Could not reset'))
        .toBe('There is no trip-type correction to undo.')
    })
  })
})
