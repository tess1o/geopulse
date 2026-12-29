import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import AppNavbar from './AppNavbar.vue'
import AppNavbarWithDatePicker from './AppNavbarWithDatePicker.vue'

const stubs = {
  Toolbar: { template: '<div><slot name="start" /><slot name="center" /><slot name="end" /></div>' },
  AppNavigation: true,
  NotificationBell: true,
  UserMenu: true,
  DateRangePicker: true,
  GlobalSearchLauncher: { name: 'GlobalSearchLauncher', template: '<button class="gp-global-search" />' }
}

describe('app navbars', () => {
  it.each([['AppNavbar', AppNavbar], ['AppNavbarWithDatePicker', AppNavbarWithDatePicker]])(
    '%s carries the global search on every page', (_, Navbar) => {
      const wrapper = mount(Navbar, { global: { plugins: [createPinia()], stubs, directives: { tooltip: () => {} } } })
      expect(wrapper.findComponent({ name: 'GlobalSearchLauncher' }).exists()).toBe(true)
    })
})
