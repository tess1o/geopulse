import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import AIAssistantTab from './AIAssistantTab.vue'

const { testAIConnection, fetchDefaultSystemMessage } = vi.hoisted(() => ({
  testAIConnection: vi.fn(),
  fetchDefaultSystemMessage: vi.fn().mockResolvedValue({ message: 'Default AI system message' })
}))

vi.mock('@/stores/ai', () => ({
  useAIStore: () => ({
    testConnection: testAIConnection,
    fetchDefaultSystemMessage
  })
}))

const TextInputStub = {
  props: ['modelValue'],
  emits: ['update:modelValue'],
  template: '<input :value="modelValue ?? \'\'" @input="$emit(\'update:modelValue\', $event.target.value)" />'
}

const DropdownStub = {
  props: ['modelValue', 'options', 'placeholder'],
  emits: ['update:modelValue'],
  template: `
    <select :value="modelValue ?? ''" :data-placeholder="placeholder" @change="$emit('update:modelValue', $event.target.value)">
      <option value=""></option>
      <option v-for="option in options" :key="option" :value="option">{{ option }}</option>
    </select>
  `
}

const globalOptions = {
  plugins: [createPinia()],
  stubs: {
    Button: {
      props: ['label', 'disabled', 'loading'],
      emits: ['click'],
      template: '<button :disabled="disabled || loading" @click="$emit(\'click\', $event)">{{ label }}</button>'
    },
    InputText: TextInputStub,
    Password: TextInputStub,
    Dropdown: DropdownStub,
    ToggleSwitch: {
      props: ['modelValue', 'disabled'],
      emits: ['update:modelValue'],
      template: '<input type="checkbox" :checked="modelValue" :disabled="disabled" v-bind="$attrs" @change="$emit(\'update:modelValue\', $event.target.checked)" />'
    },
    Textarea: TextInputStub,
    Message: { template: '<div class="message-stub"><slot /></div>' },
    SettingCard: {
      props: ['title', 'settingId'],
      template: '<section :data-setting-id="settingId"><h3>{{ title }}</h3><slot name="control" /></section>'
    }
  },
  directives: { tooltip: {} }
}

const savedSettings = (overrides = {}) => ({
  enabled: true,
  openaiApiUrl: 'https://api.openai.com/v1',
  openaiApiKeyConfigured: true,
  apiKeyRequired: true,
  customSystemMessage: 'Use concise answers.',
  ...overrides
})

const mountTab = async (initialSettings) => {
  const wrapper = mount(AIAssistantTab, { props: { initialSettings }, global: globalOptions })
  await flushPromises()
  return wrapper
}

const saveButton = (wrapper) => wrapper.findAll('button').find((button) => button.text().includes('Save AI Settings'))

describe('AIAssistantTab model settings (#721)', () => {
  it('starts without a model or a built-in model list when nothing is saved', async () => {
    const wrapper = await mountTab(savedSettings({ enabled: false, openaiModel: undefined }))

    const model = wrapper.get('#openai-model')
    expect(model.element.value).toBe('')
    expect(model.findAll('option').map((option) => option.element.value)).toEqual([''])
  })

  it('keeps a saved model and sends it back unchanged', async () => {
    const wrapper = await mountTab(savedSettings({ openaiModel: 'gpt-4o' }))

    expect(wrapper.get('#openai-model').attributes('data-placeholder')).toBe('Select or enter model name')
    await wrapper.find('form').trigger('submit')

    expect(wrapper.emitted('save').at(-1)[0]).toEqual({
      enabled: true,
      openaiApiUrl: 'https://api.openai.com/v1',
      openaiModel: 'gpt-4o',
      apiKeyRequired: true,
      customSystemMessage: 'Use concise answers.',
      reasoningEffort: null
    })
  })

  it('asks for a model before the assistant can be saved as enabled', async () => {
    const wrapper = await mountTab(savedSettings({ enabled: false, openaiModel: undefined }))

    expect(wrapper.find('#openai-model-required').exists()).toBe(false)
    await wrapper.get('#ai-enabled').setValue(true)

    expect(wrapper.get('#openai-model-required').text()).toContain('Choose a model')
    expect(saveButton(wrapper).attributes('disabled')).toBeDefined()
    await wrapper.find('form').trigger('submit')
    expect(wrapper.emitted('save')).toBeUndefined()

    testAIConnection.mockReset().mockResolvedValue(['gpt-6-luna'])
    await wrapper.get('[aria-label="Refresh provider models"]').trigger('click')
    await flushPromises()
    await wrapper.get('#openai-model').setValue('gpt-6-luna')
    expect(wrapper.find('#openai-model-required').exists()).toBe(false)
    await wrapper.find('form').trigger('submit')
    expect(wrapper.emitted('save').at(-1)[0]).toMatchObject({ enabled: true, openaiModel: 'gpt-6-luna' })
  })

  it('saves a disabled assistant without a model as no model', async () => {
    const wrapper = await mountTab(savedSettings({ enabled: false, openaiModel: undefined }))

    await wrapper.find('form').trigger('submit')

    expect(wrapper.emitted('save').at(-1)[0]).toMatchObject({ enabled: false, openaiModel: null })
  })

  it('sends the chosen reasoning effort and leaves it out when cleared', async () => {
    const wrapper = await mountTab(savedSettings({ openaiModel: 'gpt-6-luna', reasoningEffort: 'none' }))

    const effort = wrapper.get('#ai-reasoning-effort')
    expect(effort.element.value).toBe('none')
    await wrapper.find('form').trigger('submit')
    expect(wrapper.emitted('save').at(-1)[0]).toMatchObject({ reasoningEffort: 'none' })

    await effort.setValue('')
    await wrapper.find('form').trigger('submit')
    expect(wrapper.emitted('save').at(-1)[0]).toMatchObject({ reasoningEffort: null })
  })

  it('drops the fetched model list when the API URL changes', async () => {
    testAIConnection.mockReset().mockResolvedValue(['llama3', 'qwen3'])
    const wrapper = await mountTab(savedSettings({ openaiModel: 'gpt-4o' }))

    await wrapper.get('[aria-label="Refresh provider models"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('#openai-model').findAll('option')).toHaveLength(3)

    await wrapper.get('#openai-api-url').setValue('http://localhost:11434/v1')
    expect(wrapper.get('#openai-model').findAll('option')).toHaveLength(1)
    await wrapper.find('form').trigger('submit')
    expect(wrapper.emitted('save').at(-1)[0]).toMatchObject({ openaiModel: 'gpt-4o' })
  })
})
