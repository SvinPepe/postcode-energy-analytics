<script setup>
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import { api, apiBlob, branchPath, number } from '../../api'

const props = defineProps(['branches', 'role', 'initialBranch', 'canAdminister', 'showWorkLink'])
const emit = defineEmits(['open', 'openWorks', 'context'])

const region = ref(''),
  type = ref(''),
  branchID = ref(props.initialBranch || ''),
  card = ref(null),
  cardHeading = ref(null),
  cardError = ref(''),
  photos = ref([]),
  photosOpen = ref(false),
  previews = ref({}),
  error = ref(''),
  busy = ref(false),
  resetStatus = ref('')

const weekdays = [
  'Понедельник', 'Вторник', 'Среда', 'Четверг', 'Пятница', 'Суббота', 'Воскресенье',
]
watch(branchID, value => emit('context', {branch_id:value}), {immediate:true})
const regionLabel = (b) => b.region_name || `Регион ${b.region_id}`
const hasBranchChoice = computed(() => props.branches.length > 1)
const regions = computed(() => {
  const labels = new Map(props.branches.map((b) => [b.region_id, regionLabel(b)]))
  return [...labels].sort(([a], [b]) => a.localeCompare(b, 'ru', { numeric: true }))
})
const types = computed(() => {
  const typed = props.branches.filter((b) => b.type_id)
  const labels = new Map(typed.map((b) => [b.type_id, b.type_name || b.type_id]))
  return [...labels].sort(([, a], [, b]) => a.localeCompare(b, 'ru'))
})
const visibleBranches = computed(() => {
  if (!hasBranchChoice.value) return props.branches
  return props.branches.filter((b) =>
    (!region.value || b.region_id === region.value) && (!type.value || b.type_id === type.value),
  )
})
const currentBranch = computed(() =>
  visibleBranches.value.find((b) => b.branch_id === branchID.value),
)

async function openCard(id) {
  branchID.value = id
  await nextTick()
  cardHeading.value?.focus()
}

const canEditPhotos = () =>
  ['admin', 'branch_manager', 'employee'].includes(props.role)

function revokePreviews() {
  for (const url of Object.values(previews.value)) {
    URL.revokeObjectURL(url)
  }
  previews.value = {}
}

let loadSeq = 0
let previewsLoadingSeq = 0

async function loadPhotoPreviews(seq = loadSeq, target = branchID.value, list = photos.value) {
  if (!photosOpen.value || !target || !list.length || seq !== loadSeq || previewsLoadingSeq === seq) {
    return
  }
  previewsLoadingSeq = seq
  error.value = ''
  try {
    await Promise.all(
      list.map(async (p) => {
        if (previews.value[p.photo_id]) return
        const blob = await apiBlob(branchPath(target) + '/photos/' + p.photo_id)
        if (seq === loadSeq) previews.value[p.photo_id] = URL.createObjectURL(blob)
      }),
    )
  } catch (e) {
    if (seq === loadSeq) {
      error.value = e.message
      if (previewsLoadingSeq === seq) previewsLoadingSeq = 0
    }
  }
}

async function loadPhotos() {
  const seq = ++loadSeq
  previewsLoadingSeq = 0
  revokePreviews()
  photos.value = []
  error.value = ''
  const target = branchID.value
  if (!target) return
  try {
    const list = await api(branchPath(target) + '/photos')
    if (seq !== loadSeq) return
    photos.value = list
    if (photosOpen.value) {
      await loadPhotoPreviews(seq, target, list)
    }
  } catch (e) {
    if (seq === loadSeq) error.value = e.message
  }
}

function togglePhotos(event) {
  photosOpen.value = event.currentTarget.open
  if (photosOpen.value) {
    loadPhotoPreviews()
  }
}

watch(
  visibleBranches,
  (list) => {
    if (!list.some((b) => b.branch_id === branchID.value)) {
      branchID.value = list[0]?.branch_id || ''
    }
  },
  { immediate: true },
)

watch(
  branchID,
  async (id, _, onCleanup) => {
    let current = true
    onCleanup(() => { current = false })
    card.value = null
    cardError.value = ''
    loadPhotos()
    if (!id) return
    try {
      const result = await api(branchPath(id))
      if (current) card.value = result
    } catch (e) {
      if (current) cardError.value = e.message
    }
  },
  { immediate: true },
)

onUnmounted(() => {
  loadSeq++
  revokePreviews()
})
async function resetDemo() {
  if (!confirm('Вернуть показания и заявки отделений А, Б и трёх демо-аналогов к исходному примеру?')) return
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
  const target = branchID.value
  if (!file || !target) return
  busy.value = true
  error.value = ''
  try {
    const form = new FormData()
    form.append('file', file)
    await api(branchPath(target) + '/photos', {
      method: 'POST',
      body: form,
    })
    if (target === branchID.value) await loadPhotos()
  } catch (e) {
    if (target === branchID.value) error.value = e.message
  } finally {
    busy.value = false
  }
}

function choosePhoto(event) {
  upload(event.target.files[0])
  event.target.value = ''
}

async function removePhoto(id) {
  const target = branchID.value
  busy.value = true
  error.value = ''
  try {
    await api(branchPath(target) + '/photos/' + id, {
      method: 'DELETE',
    })
    if (target === branchID.value) await loadPhotos()
  } catch (e) {
    if (target === branchID.value) error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div :class="{ 'registry-layout': hasBranchChoice }">
    <section v-if="hasBranchChoice || !branches.length" class="panel">
      <h2>Доступные отделения</h2>
      <div v-if="hasBranchChoice" class="registry-filters">
        <label>Регион
          <select v-model="region">
            <option value="">Все регионы</option>
            <option v-for="[id, name] in regions" :key="id" :value="id">{{ name }}</option>
          </select>
        </label>
        <label>Тип объекта
          <select v-model="type">
            <option value="">Все типы</option>
            <option v-for="[id, name] in types" :key="id" :value="id">{{ name }}</option>
          </select>
        </label>
      </div>
      <div v-if="visibleBranches.length" class="branch-list" tabindex="0" role="region" aria-label="Список отделений">
        <table>
          <thead>
            <tr>
              <th scope="col">Отделение</th>
              <th scope="col">Регион и тип</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="b in visibleBranches" :key="b.branch_id" :class="{ selected: b.branch_id === branchID }">
              <td>
                <button
                  class="link branch-link"
                  :aria-current="b.branch_id === branchID ? 'true' : undefined"
                  @click="openCard(b.branch_id)"
                >
                  {{ b.name }}
                </button>
                <small>{{ b.branch_id }}</small>
              </td>
              <td>{{ regionLabel(b) }}<small v-if="b.type_name">{{ b.type_name }}</small></td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="branches.length" role="status">По этим фильтрам отделений нет.</p>
      <p v-else>Нет доступных отделений.</p>
    </section>
    <section v-if="currentBranch" class="panel" aria-labelledby="branch-heading">
      <small>{{ currentBranch.branch_id }} · {{ regionLabel(currentBranch) }}</small>
      <div class="fields toolbar">
        <h2 id="branch-heading" ref="cardHeading" tabindex="-1">{{ currentBranch.name }}</h2>
        <div class="branch-actions">
          <button type="button" class="quiet-button" @click="$emit('open', branchID)">
            Открыть учёт <span aria-hidden="true">→</span>
          </button>
          <button v-if="showWorkLink" type="button" class="quiet-button" @click="$emit('openWorks', branchID)">
            Заявки отделения <span aria-hidden="true">→</span>
          </button>
        </div>
      </div>
      <p v-if="cardError" role="alert">{{ cardError }}</p>
      <template v-else-if="card">
        <dl class="branch-details">
          <div class="branch-address"><dt>Адрес</dt><dd>{{ card.address || 'Нет данных' }}</dd></div>
          <div><dt>Тип объекта</dt><dd>{{ card.type_name || 'Нет данных' }}</dd></div>
          <div><dt>Этажность</dt><dd>{{ card.floors ?? 'Нет данных' }}</dd></div>
          <div><dt>Площадь</dt><dd>{{ number(card.area_m2) }} м²</dd></div>
          <div><dt>Категория потребителя</dt><dd>{{ card.consumer_category }}</dd></div>
          <div><dt>НДС в тарифе</dt><dd>{{ card.includes_vat ? 'Включён' : 'Не включён' }}</dd></div>
          <div><dt>Ответственный сотрудник</dt><dd>{{ card.employee_name || 'Нет данных' }}</dd></div>
          <div><dt>Руководитель</dt><dd>{{ card.manager_name || 'Нет данных' }}</dd></div>
        </dl>
        <details open>
          <summary>Режим работы</summary>
          <dl v-if="card.opening_hours.length" class="opening-hours">
            <div v-for="day in card.opening_hours" :key="day.iso_weekday">
              <dt>{{ weekdays[day.iso_weekday - 1] }}</dt>
              <dd>{{ day.opens_at ? `${day.opens_at}–${day.closes_at}` : 'Выходной' }}</dd>
            </div>
          </dl>
          <p v-else>Режим работы не указан.</p>
        </details>
        <details>
          <summary>Оборудование<span v-if="card.equipment.length"> · {{ card.equipment.length }}</span></summary>
          <ul v-if="card.equipment.length" class="branch-equipment">
            <li v-for="item in card.equipment" :key="item.equipment_id">
              {{ item.label }}<small>{{ item.type_name }}<span v-if="!item.active"> · Неактивно</span></small>
            </li>
          </ul>
          <p v-else>Сведения об оборудовании отсутствуют.</p>
        </details>
      </template>
      <p v-else role="status">Загружается карточка…</p>
      <p v-if="error" role="alert" class="photos-error">{{ error }}</p>
      <details class="branch-photos" :open="photosOpen" @toggle="togglePhotos">
        <summary>Фотографии<span v-if="photos.length"> · {{ photos.length }}</span></summary>
        <label v-if="canEditPhotos()">Загрузить фото (JPEG, PNG, WebP до 5 МБ)
          <input
            type="file"
            accept="image/jpeg,image/png,image/webp"
            :disabled="busy"
            @change="choosePhoto"
          />
        </label>
        <div v-if="photos.length" class="photos-grid">
          <figure v-for="p in photos" :key="p.photo_id" class="photo-card">
            <img v-if="previews[p.photo_id]" :src="previews[p.photo_id]" :alt="p.filename" />
            <figcaption>
              <small>{{ p.filename }}</small>
              <button v-if="canEditPhotos()" class="link" :disabled="busy" @click="removePhoto(p.photo_id)">Удалить</button>
            </figcaption>
          </figure>
        </div>
        <p v-else-if="!error">Фотографии отделения пока не загружены.</p>
      </details>
    </section>
  </div>
  <div v-if="canAdminister" class="panel">
    <h2>Демонстрационный пример</h2>
    <p>
      Возвращает показания отделений А, Б и трёх демо-аналогов к исходным значениям и удаляет их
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
</template>

<style scoped>
.registry-layout, .registry-filters, .branch-details {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 18px;
}
.registry-layout {
  align-items: start;
  grid-template-columns: minmax(0, .92fr) minmax(0, 1.18fr);
}
.registry-filters {
  gap: 12px;
}
.branch-list {
  max-height: 34rem;
  overflow: auto;
}
.branch-list thead {
  position: sticky;
  top: 0;
  z-index: 1;
  background: var(--surface);
}
.branch-list .selected {
  background: var(--blue-selected);
}
.branch-link {
  padding: 0;
  text-align: left;
  font-weight: 650;
}
.branch-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.branch-details {
  gap: 12px 18px;
  margin: 16px 0;
}
.branch-address {
  grid-column: 1 / -1;
}
.branch-details dt {
  font-size: 13px;
  color: var(--muted);
}
dd {
  margin: 0;
}
.opening-hours div {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  margin: 4px 0;
}
.branch-equipment {
  padding-inline-start: 20px;
}
.branch-equipment li + li {
  margin-top: 6px;
}
.branch-photos {
  border-top: 1px solid var(--stroke);
  padding-top: 14px;
}
.photos-error {
  margin: 14px 0 0;
}
@media (max-width: 1100px) {
  .registry-layout {
    grid-template-columns: 1fr;
    gap: 0;
  }
  .branch-list {
    max-height: 18rem;
  }
}
@media (max-width: 560px) {
  .registry-filters, .branch-details {
    grid-template-columns: 1fr;
  }
}
</style>
