import { createApp } from 'vue'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import { definePreset } from '@primeuix/themes'
import Aura from '@primeuix/themes/aura'
import App from './App.vue'
import './style.css'

const postal = definePreset(Aura, {
  semantic: {
    primary: {
      50: '#f0f4ff',
      100: '#dae4ff',
      200: '#bdccff',
      300: '#93a9ff',
      400: '#5975ff',
      500: '#1937ff',
      600: '#1a34e8',
      700: '#1928dc',
      800: '#1522a7',
      900: '#161e76',
      950: '#10164a',
    },
    focusRing: { width: '2px', offset: '2px' },
    formField: {
      borderRadius: '10px',
      paddingX: '0.75rem',
      paddingY: '0.55rem',
      focusRing: { width: '2px', style: 'solid', color: '#bdccff', offset: '1px' },
    },
    colorScheme: {
      light: {
        primary: {
          color: '{primary.500}',
          inverseColor: '#fff',
          hoverColor: '{primary.700}',
          activeColor: '{primary.800}',
        },
        formField: {
          borderColor: '#ccd2e8',
          hoverBorderColor: '#93a9ff',
          focusBorderColor: '{primary.color}',
          color: '#252630',
        },
        highlight: {
          background: '#dae4ff',
          focusBackground: '#dae4ff',
          color: '#1a34e8',
          focusColor: '#1a34e8',
        },
      },
    },
  },
  components: {
    button: {
      root: { borderRadius: '10px', fontWeight: '600' },
    },
    select: {
      root: { borderRadius: '10px' },
      overlay: { borderRadius: '12px' },
    },
    tag: {
      root: { borderRadius: '8px', fontWeight: '600', fontSize: '0.75rem' },
    },
    dialog: {
      root: { borderRadius: '18px' },
    },
    drawer: {
      root: { borderColor: '#dfe1f4' },
    },
  },
})

createApp(App)
  .use(PrimeVue, {
    theme: { preset: postal, options: { darkModeSelector: '.dark' } },
    locale: {
      emptyFilterMessage: 'Совпадений не найдено',
      emptySearchMessage: 'Совпадений не найдено',
      emptyMessage: 'Нет доступных вариантов',
      aria: {
        close: 'Закрыть',
        previous: 'Предыдущий',
        next: 'Следующий',
        navigation: 'Навигация',
        pageLabel: 'Страница {page}',
      },
    },
  })
  .use(ToastService)
  .mount('#app')
