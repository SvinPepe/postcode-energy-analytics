import { createApp } from 'vue'
import PrimeVue from 'primevue/config'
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
      borderRadius: '8px',
      focusRing: { width: '2px', style: 'solid', color: '#bdccff', offset: '1px' },
    },
    colorScheme: {
      light: {
        primary: { color: '{primary.500}', inverseColor: '#fff', hoverColor: '{primary.700}', activeColor: '{primary.800}' },
        formField: {
          borderColor: '#ccd2e8',
          hoverBorderColor: '#93a9ff',
          focusBorderColor: '{primary.color}',
          color: '#252630',
        },
        highlight: { background: '#dae4ff', focusBackground: '#dae4ff', color: '#1a34e8', focusColor: '#1a34e8' },
      },
    },
  },
  components: {
    button: { root: { borderRadius: '10px', fontWeight: '600' } },
  },
})

createApp(App)
  .use(PrimeVue, {
    theme: { preset: postal, options: { darkModeSelector: '.dark' } },
  })
  .mount('#app')
