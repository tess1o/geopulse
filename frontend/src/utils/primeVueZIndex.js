// Bases for PrimeVue overlays appended to <body>. PrimeVue starts overlays and menus at 1000, under the app's own
// layers: on phones the timeline sheet sits at 1050, so the navbar date picker and its preset dropdown opened behind
// it (#707). Every layer starts at PrimeVue's modal base instead, above anything a page positions.
export const primeVueZIndex = {
    modal: 1100,
    overlay: 1100,
    menu: 1100,
    tooltip: 1100
}
