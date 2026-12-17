const MESSAGE_KEYS = {
  AI_DISABLED: 'aiChat.toasts.aiDisabledError',
  AI_API_KEY_REQUIRED: 'aiChat.toasts.apiKeyRequiredError',
  AI_CONTEXT_TOO_LARGE: 'aiChat.toasts.contextTooLargeError',
  AI_RATE_LIMITED: 'aiChat.toasts.rateLimitedError',
  AI_PROVIDER_AUTHENTICATION_FAILED: 'aiChat.toasts.authFailedError',
  AI_MODEL_NOT_SELECTED: 'aiChat.toasts.modelNotSelectedError',
  AI_MODEL_UNAVAILABLE: 'aiChat.toasts.modelUnavailableError',
  INVALID_AI_REQUEST: 'aiChat.toasts.invalidRequestError'
}

/** Localized chat error for a normalized API problem; unknown codes fall back to the server's detail. */
export const aiChatErrorMessage = (problem, t) => {
  const key = MESSAGE_KEYS[problem.code]
  return key ? t(key, problem.parameters || {}) : problem.detail
}
