<script setup>
import { computed, onUnmounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import QRCode from 'qrcode'
import { localPhotoOrigin, meterPhoto, phoneCaptureLink } from './meterPhoto'
import PhotoReadingResult from './PhotoReadingResult.vue'

const props = defineProps(['branchPath', 'meter', 'resource', 'period', 'disabled', 'active'])
const emit = defineEmits(['use-reading'])
const desktopPath = props.branchPath
const configuredOrigin = new URLSearchParams(location.search).get('photo-origin')
const origin = ref(configuredOrigin || sessionStorage.getItem('energy.photo-origin') || (localPhotoOrigin ? '' : location.origin))
const ticket = ref('')
const state = ref('')
const reading = ref(null)
const qr = ref('')
const busy = ref(false)
const error = ref('')
const copyStatus = ref('')
const linkField = ref(null)
let timer
let requestID = 0

const previewLink = computed(() => phoneCaptureLink(location.origin, ticket.value))
const phoneLink = computed(() => phoneCaptureLink(origin.value.trim(), ticket.value) || previewLink.value)
const localPreview = computed(() => localPhotoOrigin && phoneLink.value === previewLink.value)
const currentTicket = computed(() => ticket.value && state.value !== 'expired')
const link = computed(() => currentTicket.value && state.value === 'waiting' ? phoneLink.value : '')

watch(link, async (address) => {
  qr.value = ''
  copyStatus.value = ''
  if (!address) return
  const image = await QRCode.toDataURL(address, { width: 288, margin: 4, color: { dark: '#101D49', light: '#FFFFFF' } }).catch(() => '')
  if (address === link.value) qr.value = image
}, { immediate: true })

function stop() {
  requestID++
  clearTimeout(timer)
  busy.value = false
  ticket.value = ''
  state.value = ''
  reading.value = null
  error.value = ''
  copyStatus.value = ''
}

watch(() => [props.meter, props.resource, props.period], stop)
onUnmounted(stop)

watch(
  [() => props.active, () => props.disabled, () => props.meter, () => props.resource, () => props.period],
  ([active, disabled]) => {
    if (active && !disabled && !ticket.value && !busy.value) createLink()
  },
  { immediate: true, flush: 'post' },
)

async function createLink() {
  stop()
  const id = requestID
  busy.value = true
  const { meter, resource, period } = props
  try {
    const result = await meterPhoto(desktopPath, {
      method: 'POST', data: { meter_id: meter, resource_id: resource, period },
    })
    if (id !== requestID) return
    ticket.value = result.ticket
    state.value = result.state
    timer = setTimeout(() => poll(result.ticket), 850)
  } catch (err) {
    if (id === requestID) error.value = err.message
  } finally {
    if (id === requestID) busy.value = false
  }
}

async function poll(id) {
  try {
    const result = await meterPhoto(`${desktopPath}/${id}`)
    if (id !== ticket.value) return
    error.value = ''
    state.value = result.state
    reading.value = result.reading || null
  } catch (err) {
    if (id !== ticket.value) return
    if ([401, 403, 410].includes(err.status)) state.value = 'expired'
    error.value = err.message
  }
  if (state.value !== 'ready' && state.value !== 'expired' && id === ticket.value) {
    timer = setTimeout(() => poll(id), 1000)
  }
}

async function copyLink() {
  try {
    await navigator.clipboard.writeText(link.value)
    copyStatus.value = 'Ссылка скопирована'
  } catch {
    linkField.value?.select()
    copyStatus.value = 'Ссылка выделена. Скопируйте её вручную.'
  }
}

function rememberOrigin() {
  sessionStorage.setItem('energy.photo-origin', origin.value.trim())
}
</script>

<template>
  <div class="photo-reading">
    <p v-if="busy" class="photo-progress" role="status"><span aria-hidden="true" />Готовим ссылку на мобильный экран…</p>
    <Button v-else-if="!currentTicket" type="button" :label="state === 'expired' ? 'Обновить ссылку' : 'Создать ссылку'"
      :disabled="disabled" @click="createLink" />
    <div v-if="link" class="photo-share">
      <div v-if="qr" class="photo-qr">
        <img :src="qr" width="192" height="192" :alt="localPreview ? 'QR-код с локальной ссылкой' : 'QR-код для загрузки фото счётчика'" />
      </div>
      <div class="photo-share-copy">
        <h3>{{ localPreview ? 'Локальный просмотр' : 'Съёмка на телефоне' }}</h3>
        <p v-if="localPreview">Откройте экран съёмки на этом компьютере. Для перехода с телефона по QR укажите адрес стенда в сети.</p>
        <p v-else role="status">Ожидаем фото. Ссылка действует 10 минут.</p>
        <label>{{ localPreview ? 'Локальная ссылка' : 'Мобильная ссылка' }}<input ref="linkField" :value="link" readonly /></label>
        <div class="photo-actions">
          <Button type="button" label="Скопировать ссылку" severity="secondary" @click="copyLink" />
          <a :href="previewLink" target="_blank" rel="noopener noreferrer">Открыть мобильный экран</a>
        </div>
        <p v-if="copyStatus" role="status">{{ copyStatus }}</p>
      </div>
    </div>
    <p v-else-if="state === 'processing'" class="photo-progress" role="status"><span aria-hidden="true" />Фото получено. Готовим демонстрационный результат…</p>
    <div v-if="reading">
      <PhotoReadingResult :reading="reading" />
      <div class="photo-actions">
        <Button type="button" label="Подставить в форму" :disabled="disabled" @click="emit('use-reading', reading)" />
        <Button type="button" label="Новый QR-код" severity="secondary" :disabled="disabled" @click="createLink" />
      </div>
    </div>
    <details v-if="localPhotoOrigin && !reading" class="photo-address">
      <summary>Адрес для телефона</summary>
      <label>Адрес стенда в сети
        <input v-model="origin" type="url" maxlength="220" placeholder="http://192.168.0.10:18084" @change="rememberOrigin" />
      </label>
      <p>При локальном запуске укажите адрес в общей Wi-Fi сети или HTTPS-адрес стенда.</p>
    </details>
    <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
  </div>
</template>
