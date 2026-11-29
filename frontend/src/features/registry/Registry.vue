<script setup>
import { ref, watch, onUnmounted } from 'vue'
import Button from 'primevue/button'
import { api, apiBlob, branchPath, number } from '../../api'

const props = defineProps(['branches', 'role'])
defineEmits(['open'])

const photoBranch = ref(props.branches[0]?.branch_id || ''),
  photos = ref([]),
  previews = ref({}),
  error = ref(''),
  busy = ref(false),
  resetStatus = ref('')

const canEditPhotos = () =>
  ['admin', 'branch_manager', 'employee'].includes(props.role)

function revokePreviews() {
  for (const url of Object.values(previews.value)) {
    URL.revokeObjectURL(url)
  }
  previews.value = {}
}

let loadSeq = 0

async function loadPhotos() {
  const seq = ++loadSeq
  revokePreviews()
  if (!photoBranch.value) {
    photos.value = []
    return
  }
  error.value = ''
  const target = photoBranch.value
  const list = await api(branchPath(target) + '/photos')
  if (seq !== loadSeq) return
  photos.value = list
  const entries = await Promise.all(
    list.map(async (p) => {
      const blob = await apiBlob(branchPath(target) + '/photos/' + p.photo_id)
      return [p.photo_id, URL.createObjectURL(blob)]
    }),
  )
  if (seq !== loadSeq) {
    for (const [, url] of entries) URL.revokeObjectURL(url)
    return
  }
  previews.value = Object.fromEntries(entries)
}

watch(
  () => props.branches,
  (list) => {
    if (!list.some((b) => b.branch_id === photoBranch.value)) {
      photoBranch.value = list[0]?.branch_id || ''
    }
  },
  { immediate: true },
)

watch(
  photoBranch,
  () => {
    loadPhotos().catch((e) => (error.value = e.message))
  },
  { immediate: true },
)

onUnmounted(revokePreviews)
async function resetDemo() {
  if (!confirm('Вернуть показания и заявки отделений А и Б к исходному примеру?')) return
  busy.value = true
  resetStatus.value = ''
  try {
    resetStatus.value = (await api('/demo/reset', { method: 'POST' })).message
  } catch (e) {
    resetStatus.value = e.message
  } finally {
    busy.value = false
  }
}

async function upload(file) {
  if (!file || !photoBranch.value) return
  busy.value = true
  error.value = ''
  try {
    const form = new FormData()
    form.append('file', file)
    await api(branchPath(photoBranch.value) + '/photos', {
      method: 'POST',
      body: form,
    })
    await loadPhotos()
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function removePhoto(id) {
  busy.value = true
  error.value = ''
  try {
    await api(branchPath(photoBranch.value) + '/photos/' + id, {
      method: 'DELETE',
    })
    await loadPhotos()
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="panel">
    <h2>Доступные отделения</h2>
    <table>
      <thead>
        <tr>
          <th>Отделение</th>
          <th>Регион</th>
          <th>Площадь</th>
          <th></th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="b in branches" :key="b.branch_id">
          <td>
            <strong>{{ b.name }}</strong
            ><small>{{ b.branch_id }}</small>
          </td>
          <td>{{ b.region_id }}</td>
          <td>{{ number(b.area_m2) }} м²</td>
          <td>
            <button class="link" @click="$emit('open', b.branch_id)">
              Открыть учёт →
            </button>
          </td>
        </tr>
      </tbody>
    </table>
    <p v-if="!branches.length">Нет доступных отделений.</p>
  </div>
  <div v-if="role === 'admin'" class="panel">
    <h2>Демонстрационный пример</h2>
    <p>
      Возвращает показания отделений А и Б к исходным значениям и удаляет их
      заявки. История исправлений показаний сохраняется.
    </p>
    <Button
      label="Сбросить демо-данные"
      severity="secondary"
      :disabled="busy"
      @click="resetDemo"
    />
    <p role="status">{{ resetStatus }}</p>
  </div>
  <div v-if="branches.length" class="panel">
    <div class="fields toolbar">
      <h2>Фотографии отделения</h2>
      <label
        >Отделение<select v-model="photoBranch">
          <option v-for="b in branches" :key="b.branch_id" :value="b.branch_id">
            {{ b.name }}
          </option>
        </select></label
      >
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <label v-if="canEditPhotos()"
      >Загрузить фото (JPEG, PNG, WebP до 5 МБ)<input
        type="file"
        accept="image/jpeg,image/png,image/webp"
        :disabled="busy"
        @change="
          (e) => {
            if (e.target.files[0]) upload(e.target.files[0])
            e.target.value = ''
          }
        "
    /></label>
    <div v-if="photos.length" class="photos-grid">
      <figure v-for="p in photos" :key="p.photo_id" class="photo-card">
        <img
          v-if="previews[p.photo_id]"
          :src="previews[p.photo_id]"
          :alt="p.filename"
        />
        <figcaption>
          <small>{{ p.filename }}</small>
          <button
            v-if="canEditPhotos()"
            class="link"
            :disabled="busy"
            @click="removePhoto(p.photo_id)"
          >
            Удалить
          </button>
        </figcaption>
      </figure>
    </div>
    <p v-else>Фотографии отделения пока не загружены.</p>
  </div>
</template>
