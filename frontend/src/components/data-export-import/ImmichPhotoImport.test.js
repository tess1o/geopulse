import { flushPromises, mount } from '@vue/test-utils'
import { reactive, toRefs } from 'vue'
import ImmichPhotoImport from './ImmichPhotoImport.vue'

const mocks = vi.hoisted(() => ({
  toast: { add: vi.fn() },
  router: { push: vi.fn() },
  immichState: null,
  immichStore: null,
  exportImportStore: {
    setCurrentImportJob: vi.fn(),
    addImportJob: vi.fn()
  }
}))

vi.mock('primevue/usetoast', () => ({ useToast: () => mocks.toast }))
vi.mock('vue-router', () => ({ useRouter: () => mocks.router }))
vi.mock('pinia', async (importOriginal) => ({
  ...(await importOriginal()),
  storeToRefs: (store) => toRefs(store.state)
}))
vi.mock('@/stores/immich', () => ({ useImmichStore: () => mocks.immichStore }))
vi.mock('@/stores/exportImport', () => ({ useExportImportStore: () => mocks.exportImportStore }))
vi.mock('@/composables/useTimezone', () => ({
  useTimezone: () => ({
    getPrimeVueDatePickerFormat: () => 'yy-mm-dd',
    formatDateDisplay: (value) => String(value).slice(0, 10),
    formatTime: (value) => String(value).slice(11, 16),
    createFromCalendar: (value) => value,
    startOfDayUtc: () => '2015-06-01T00:00:00.000Z',
    endOfDayUtc: () => '2015-06-30T23:59:59.999Z'
  })
}))

const ButtonStub = {
  props: ['label', 'disabled', 'loading'],
  emits: ['click'],
  template: '<button :disabled="disabled || loading" @click="$emit(\'click\')">{{ label }}</button>'
}

const preview = (overrides = {}) => ({
  photosFound: 5,
  photosUsed: 3,
  skipped: { notAnImage: 0, notOwned: 1, archivedOrHidden: 0, noTime: 0, noLocation: 0, dayHasTracking: 1 },
  stayCount: 2,
  daysFilled: 1,
  firstDay: '2015-06-01',
  lastDay: '2015-06-01',
  stays: [
    { startTime: '2015-06-01T10:00:00Z', endTime: '2015-06-01T10:15:00Z', latitude: 50.4501, longitude: 30.5234, photoCount: 1, photoId: 'a' },
    { startTime: '2015-06-01T11:00:00Z', endTime: '2015-06-01T12:10:00Z', latitude: 50.47, longitude: 30.56, photoCount: 2, photoId: 'b' }
  ],
  ...overrides
})

const mountPanel = () => mount(ImmichPhotoImport, {
  global: {
    stubs: {
      Button: ButtonStub,
      Checkbox: true,
      DatePicker: true,
      MultiSelect: true,
      ConfirmDialog: true
    }
  }
})

const clickButton = async (wrapper, label) => {
  const button = wrapper.findAll('button').find(candidate => candidate.text().startsWith(label))
  expect(button, `button "${label}"`).toBeTruthy()
  await button.trigger('click')
  await flushPromises()
}

describe('ImmichPhotoImport', () => {
  beforeEach(() => {
    mocks.toast.add.mockReset()
    mocks.router.push.mockReset()
    mocks.exportImportStore.setCurrentImportJob.mockReset()
    mocks.exportImportStore.addImportJob.mockReset()
    mocks.immichState = reactive({ isConfigured: true, configLoading: false })
    mocks.immichStore = {
      state: mocks.immichState,
      fetchConfig: vi.fn().mockResolvedValue({ enabled: true }),
      listAlbums: vi.fn().mockResolvedValue([{ id: 'album-1', albumName: 'Italy 2015' }]),
      previewTimelineImport: vi.fn().mockResolvedValue(preview()),
      startTimelineImport: vi.fn().mockResolvedValue({ importJobId: 'job-1', status: 'validating' }),
      removeImportedPoints: vi.fn()
    }
  })

  it('points to the Immich settings when Immich is not connected', async () => {
    mocks.immichState.isConfigured = false
    const wrapper = mountPanel()
    await flushPromises()

    expect(wrapper.text()).toContain('Connect Immich in your profile')
    expect(mocks.immichStore.listAlbums).not.toHaveBeenCalled()
    await clickButton(wrapper, 'Open Immich settings')
    expect(mocks.router.push).toHaveBeenCalledWith({ path: '/app/profile', query: { tab: 'connectedApps', app: 'immich' } })
  })

  it('previews the planned stays and the photos left out, then starts the import', async () => {
    const wrapper = mountPanel()
    await flushPromises()
    expect(mocks.immichStore.listAlbums).toHaveBeenCalled()

    await clickButton(wrapper, 'Preview')
    expect(mocks.immichStore.previewTimelineImport).toHaveBeenCalledWith({ albumIds: [], startTime: null, endTime: null })

    const text = wrapper.text()
    expect(text).toContain('Photos found')
    expect(text).toContain('Shared by other Immich users: 1')
    expect(text).toContain('On days that already have GPS data: 1')
    expect(text).not.toContain('Videos')
    expect(wrapper.findAll('.immich-stay')).toHaveLength(2)
    expect(text).toContain('Photos: 2')

    await clickButton(wrapper, 'Import stays (2)')
    expect(mocks.immichStore.startTimelineImport).toHaveBeenCalledWith({ albumIds: [], startTime: null, endTime: null })
    expect(mocks.exportImportStore.setCurrentImportJob).toHaveBeenCalledWith({ importJobId: 'job-1', status: 'validating' })
    expect(wrapper.emitted('started')[0][0]).toEqual({ importJobId: 'job-1', status: 'validating' })
    // The preview is consumed by the import
    expect(wrapper.find('.immich-preview').exists()).toBe(false)
  })

  it('offers no import when no photo can be added', async () => {
    mocks.immichStore.previewTimelineImport.mockResolvedValue(preview({ photosUsed: 0, stayCount: 0, daysFilled: 0, firstDay: null, lastDay: null, stays: [] }))
    const wrapper = mountPanel()
    await flushPromises()

    await clickButton(wrapper, 'Preview')

    expect(wrapper.text()).toContain('None of these photos can be added')
    expect(wrapper.findAll('button').some(button => button.text().startsWith('Import stays'))).toBe(false)
  })
})
