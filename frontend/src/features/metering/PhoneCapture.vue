<script setup>
import { onMounted, onUnmounted, ref } from 'vue'
import Button from 'primevue/button'
import { meterPhoto, photoFormats, photoUploadLimit } from './meterPhoto'
import PhotoReadingResult from './PhotoReadingResult.vue'
import './photo-reading.css'

const { ticket } = defineProps({ ticket: { type: String, required: true } })
const camera = ref(null)
const gallery = ref(null)
const state = ref('loading')
const reading = ref(null)
const error = ref('')
let timer
let stopped = false

function apply(result) {
  state.value = result.state
  reading.value = result.reading || null
  if (result.state === 'processing' && !stopped) timer = setTimeout(load, 850)
}

async function load() {
  try {
    apply(await meterPhoto('/capture', { ticket }))
    error.value = ''
  } catch (err) {
    if (err.status === 410) state.value = 'expired'
    error.value = err.message
  }
}

async function submit(input) {
  const photo = input.files[0]
  input.value = ''
  if (!photo || state.value !== 'waiting') return
  error.value = ''
  if (photo.size > photoUploadLimit) {
    error.value = 'Выберите снимок размером до 12 МБ.'
    return
  }
  state.value = 'uploading'
  try {
    apply(await meterPhoto('/capture', { method: 'POST', ticket, photo }))
  } catch (err) {
    state.value = err.status === 410 ? 'expired' : 'waiting'
    error.value = err.message
  }
}

onMounted(() => {
  if (/^[A-Za-z0-9_-]{32}$/.test(ticket)) load()
  else {
    state.value = 'expired'
    error.value = 'Откройте ссылку из кабинета «Энергоучёт» или отсканируйте QR-код.'
  }
})
onUnmounted(() => {
  stopped = true
  clearTimeout(timer)
})
</script>

<template>
  <main class="phone-capture">
    <section class="panel phone-card" aria-labelledby="phone-heading">
      <h1 id="phone-heading">Сфотографируйте счётчик</h1>
      <p>Поместите дисплей счётчика в кадр. После съёмки фото отправится в кабинет.</p>

      <template v-if="state === 'waiting'">
        <div class="phone-art" aria-hidden="true">
          <svg viewBox="0 0 104 84" fill="none" stroke-linecap="round" stroke-linejoin="round">
            <path d="M7 23V7h17m56 0h17v16m0 38v16H80m-56 0H7V61" stroke="#1937ff" stroke-width="3" />
            <rect x="25" y="23" width="54" height="38" rx="9" fill="#fff" stroke="#1937ff" stroke-width="2" />
            <path d="M37 47V36h30v11z" fill="#e8edff" stroke="#1937ff" stroke-width="2" />
            <path d="M45 40h1m5 0h1m5 0h1m-12 4h1m5 0h1m5 0h1m-10 10h6" stroke="#1937ff" stroke-width="1.5" />
          </svg>
        </div>
        <input ref="camera" hidden type="file" accept="image/*" capture="environment" @change="submit($event.target)" />
        <input ref="gallery" hidden type="file" :accept="photoFormats" @change="submit($event.target)" />
        <div class="phone-actions">
          <Button type="button" label="Сделать фото" @click="camera.click()" />
          <Button type="button" label="Выбрать из галереи" severity="secondary" @click="gallery.click()" />
        </div>
        <p class="phone-help">JPEG, PNG, WebP или HEIC до 12 МБ</p>
      </template>

      <p v-if="state === 'loading' && !error" class="photo-progress" role="status"><span aria-hidden="true" />Проверяем ссылку…</p>
      <p v-if="state === 'uploading'" class="photo-progress" role="status"><span aria-hidden="true" />Отправляем фото…</p>
      <p v-if="state === 'processing' && !error" class="photo-progress" role="status"><span aria-hidden="true" />Фото получено. Готовим демонстрационный результат…</p>
      <PhotoReadingResult v-if="reading" :reading="reading" />
      <p v-if="reading">Результат появился в кабинете. Эту страницу можно закрыть.</p>
      <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
      <Button v-if="error && ['loading', 'processing'].includes(state)" type="button" label="Проверить ещё раз" @click="load" />
    </section>
  </main>
</template>
