import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import DeleteAccountSection from './DeleteAccountSection.vue'
import { useAuthStore } from '@/stores/auth'

const push = vi.fn()
const addToast = vi.fn()
const post = vi.hoisted(() => vi.fn())

vi.mock('vue-router', async (original) => ({ ...(await original()), useRouter: () => ({ push }) }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: addToast }) }))
vi.mock('@/utils/apiService', () => ({ default: { post, clearAuthData: vi.fn() } }))

const input = { props: ['modelValue'], emits: ['update:modelValue'], template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />' }

const mountSection = async (props) => {
  const wrapper = mount(DeleteAccountSection, {
    props,
    global: {
      stubs: {
        Button: { props: ['label', 'disabled', 'loading'], template: '<button :disabled="disabled">{{ label }}</button>' },
        Dialog: { props: ['visible'], template: '<div v-if="visible"><slot /></div>' },
        InputText: input,
        Password: input
      }
    }
  })
  await wrapper.find('[data-testid="delete-account"]').trigger('click')
  return wrapper
}

const confirmButton = wrapper => wrapper.find('[data-testid="confirm-delete-account"]')

describe('DeleteAccountSection', () => {
  let store

  beforeEach(() => {
    vi.clearAllMocks()
    setActivePinia(createPinia())
    store = useAuthStore()
    store.user = { email: 'Me@example.com' }
    store.isAuthenticated = true
  })

  it('deletes with the password, signs out and leaves the page', async () => {
    post.mockResolvedValue({ status: 'QUEUED' })
    const wrapper = await mountSection({ hasPassword: true })
    expect(confirmButton(wrapper).attributes('disabled')).toBeDefined()

    await wrapper.find('input').setValue('secret')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(post).toHaveBeenCalledWith('/users/me/deletion', { password: 'secret' })
    expect(store.isAuthenticated).toBe(false)
    expect(push).toHaveBeenCalledWith('/')
  })

  it('stays signed in and says so when the password is wrong', async () => {
    post.mockRejectedValue(Object.assign(new Error('Request failed with status code 400'), {
      response: { status: 400, data: { status: 400, code: 'INVALID_PASSWORD', detail: 'Invalid password' } }
    }))
    const wrapper = await mountSection({ hasPassword: true })
    await wrapper.find('input').setValue('wrong')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(wrapper.find('[role="alert"]').text()).toBe('The password is incorrect.')
    expect(store.isAuthenticated).toBe(true)
    expect(push).not.toHaveBeenCalled()
  })

  it('shows why the server refused', async () => {
    const detail = 'At least one active administrator must remain'
    post.mockRejectedValue(Object.assign(new Error('Request failed with status code 400'), {
      response: { status: 400, data: { status: 400, code: 'ADMIN_USER_UPDATE_INVALID', detail } }
    }))
    const wrapper = await mountSection({ hasPassword: true })
    await wrapper.find('input').setValue('secret')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(wrapper.find('[role="alert"]').text()).toContain(detail)
    expect(store.isAuthenticated).toBe(true)
  })

  it('asks an account without a password for its email', async () => {
    post.mockResolvedValue({})
    const wrapper = await mountSection({ hasPassword: false })
    await wrapper.find('input').setValue('other@example.com')
    await wrapper.find('form').trigger('submit')
    expect(post).not.toHaveBeenCalled()

    await wrapper.find('input').setValue(' me@example.com ')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(post).toHaveBeenCalledWith('/users/me/deletion', { email: 'me@example.com' })
  })
})
