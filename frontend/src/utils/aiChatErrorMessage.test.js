import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en/aiChat.js'
import { aiChatErrorMessage } from './aiChatErrorMessage'

const { t } = createI18n({ legacy: false, locale: 'en', messages: { en: { aiChat: en } } }).global

describe('aiChatErrorMessage', () => {
  it('names the model the provider does not offer', () => {
    const problem = { code: 'AI_MODEL_UNAVAILABLE', parameters: { model: 'gpt-3.5-turbo' }, detail: 'server detail' }

    expect(aiChatErrorMessage(problem, t))
      .toBe('The AI provider does not offer the model “gpt-3.5-turbo”. Choose another model in your AI settings.')
  })

  it('asks for a model when none is set', () => {
    expect(aiChatErrorMessage({ code: 'AI_MODEL_NOT_SELECTED', parameters: {} }, t))
      .toBe('No model is set. Choose one in your AI settings.')
  })

  it('keeps the existing messages and falls back to the server detail', () => {
    expect(aiChatErrorMessage({ code: 'AI_RATE_LIMITED', parameters: {} }, t))
      .toBe('The AI provider rate limit was reached. Please try again later.')
    expect(aiChatErrorMessage({ code: 'SOMETHING_ELSE', parameters: {}, detail: 'server detail' }, t))
      .toBe('server detail')
  })
})
