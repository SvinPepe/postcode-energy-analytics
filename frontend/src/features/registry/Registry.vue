<script setup>
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import Tag from 'primevue/tag'
import { useToast } from 'primevue/usetoast'
import { api, apiBlob, branchPath, number } from '../../api'
import AppIcon from '../../components/AppIcon.vue'
import CustomFields from './CustomFields.vue'

const props = defineProps(['branches', 'role', 'initialBranch', 'mobileDirect', 'canAdminister', 'showWorkLink', 'showAnalyticsLink', 'catalog'])
const emit = defineEmits(['open', 'openWorks', 'selectBranch', 'context', 'analytics'])
const toast = useToast()

const region = ref('__all__'),
  type = ref('__all__'),
  search = ref(''),
  branchID = ref(props.initialBranch || ''),
  mobileShowCard = ref(Boolean(props.mobileDirect)),
  card = ref(null),
  cardHeading = ref(null),
  cardError = ref(''),
  photos = ref([]),
  previews = ref({}),
  lightboxPhoto = ref(null),
  error = ref(''),
  busy = ref(false),
  resetStatus = ref('')

const weekdays = [
  'Понедельник', 'Вторник', 'Среда', 'Четверг', 'Пятница', 'Суббота', 'Воскресенье',
]
watch(branchID, value => emit('context', {branch_id:value}), {immediate:true})
const regionLabel = (b) => b.region_name || `Регион ${b.region_id}`
const hasBranchChoice = computed(() => props.branches.length > 1)

const regionOptions = computed(() => {
  const labels = new Map(props.branches.map((b) => [b.region_id, regionLabel(b)]))
  const sorted = [...labels]
    .sort(([a], [b]) => a.localeCompare(b, 'ru', { numeric: true }))
    .map(([id, name]) => ({ id, name }))
  return [{ id: '__all__', name: 'Все регионы' }, ...sorted]
})

const typeOptions = computed(() => {
  const typed = props.branches.filter((b) => b.type_id)
  const labels = new Map(typed.map((b) => [b.type_id, b.type_name || b.type_id]))
  const sorted = [...labels]
    .sort(([, a], [, b]) => a.localeCompare(b, 'ru'))
    .map(([id, name]) => ({ id, name }))
  return [{ id: '__all__', name: 'Все типы' }, ...sorted]
})

const visibleBranches = computed(() => {
  if (!hasBranchChoice.value) return props.branches
  const term = search.value.trim().toLocaleLowerCase('ru')
  return props.branches.filter(
    (b) =>
      (region.value === '__all__' || b.region_id === region.value) &&
      (type.value === '__all__' || b.type_id === type.value) &&
      (!term ||
        `${b.name} ${b.branch_id} ${b.address || ''} ${regionLabel(b)} ${b.type_name || ''}`
          .toLocaleLowerCase('ru')
          .includes(term)),
  )
})

const currentBranch = computed(() =>
  visibleBranches.value.find((b) => b.branch_id === branchID.value),
)

async function openCard(id) {
  branchID.value = id
  mobileShowCard.value = true
  emit('selectBranch', id)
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
  if (!target || !list.length || seq !== loadSeq || previewsLoadingSeq === seq) {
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
    await loadPhotoPreviews(seq, target, list)
  } catch (e) {
    if (seq === loadSeq) error.value = e.message
  }
}

watch(
  () => props.initialBranch,
  (id) => {
    if (id && props.branches.some((b) => b.branch_id === id)) {
      branchID.value = id
      mobileShowCard.value = true
    }
  },
)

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
    onCleanup(() => {
      current = false
    })
    card.value = null
    cardError.value = ''
    if (id) emit('selectBranch', id)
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
    toast.add({ severity: 'success', summary: 'Демо-данные сброшены', detail: resetStatus.value, life: 3200 })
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
    toast.add({ severity: 'success', summary: 'Фотография загружена', detail: file.name, life: 2600 })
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
    if (lightboxPhoto.value?.photo_id === id) lightboxPhoto.value = null
    toast.add({ severity: 'info', summary: 'Фотография удалена', life: 2400 })
    if (target === branchID.value) await loadPhotos()
  } catch (e) {
    if (target === branchID.value) error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div :class="{ 'registry-layout': hasBranchChoice, 'mobile-card-active': mobileShowCard }">
    <section v-if="hasBranchChoice || !branches.length" class="panel registry-list-panel">
      <div class="toolbar">
        <h2>Объекты <span v-if="visibleBranches.length" class="count-pill">{{ visibleBranches.length }}</span></h2>
      </div>
      <div v-if="hasBranchChoice" class="registry-filters">
        <label class="filter-search">
          Поиск объекта
          <InputText v-model="search" type="search" placeholder="Название, адрес, код или регион" />
        </label>
        <label>
          Регион
          <Select v-model="region" :options="regionOptions" optionLabel="name" optionValue="id" />
        </label>
        <label>
          Тип объекта
          <Select v-model="type" :options="typeOptions" optionLabel="name" optionValue="id" />
        </label>
      </div>

      <div v-if="visibleBranches.length" class="branch-list" tabindex="0" role="listbox" aria-label="Список объектов">
        <button
          v-for="b in visibleBranches"
          :key="b.branch_id"
          type="button"
          role="option"
          class="branch-item"
          :class="{ selected: b.branch_id === branchID }"
          :aria-selected="b.branch_id === branchID"
          @click="openCard(b.branch_id)"
        >
          <div class="branch-item-top">
            <strong>{{ b.name }}</strong>
            <span class="branch-code">{{ b.branch_id }}</span>
          </div>
          <div class="branch-item-sub">
            <small class="branch-meta-line">{{ regionLabel(b) }}<template v-if="b.type_name"> · {{ b.type_name }}</template></small>
            <small v-if="b.address" class="branch-address-line" :title="b.address">{{ b.address }}</small>
          </div>
        </button>
      </div>
      <p v-else-if="branches.length" class="muted" role="status">По этим фильтрам отделений нет.</p>
      <p v-else class="muted">Нет доступных отделений.</p>
    </section>

    <section v-if="currentBranch" class="panel registry-card-panel" aria-labelledby="branch-heading">
      <button
        v-if="hasBranchChoice"
        type="button"
        class="quiet-button mobile-back-btn"
        @click="mobileShowCard = false"
      >
        <AppIcon name="arrowLeft" :size="15" />
        К списку отделений
      </button>

      <div class="card-header">
        <div>
          <small class="card-eyebrow">{{ currentBranch.branch_id }} · {{ regionLabel(currentBranch) }}</small>
          <h2 id="branch-heading" ref="cardHeading" tabindex="-1">{{ currentBranch.name }}</h2>
        </div>
        <div class="branch-actions">
          <Button type="button" label="Открыть учёт" size="small" @click="$emit('open', branchID)" />
          <Button v-if="showAnalyticsLink" type="button" label="Разобрать расход" size="small" severity="secondary" outlined @click="emit('analytics', branchID)" />
          <Button
            v-if="showWorkLink"
            type="button"
            label="Заявки отделения"
            severity="secondary"
            outlined
            size="small"
            @click="$emit('openWorks', branchID)"
          />
        </div>
      </div>

      <p v-if="cardError" class="notice notice-error" role="alert">{{ cardError }}</p>
      <template v-else-if="card">
        <dl class="branch-details">
          <div class="spec-card branch-address">
            <dt>Адрес</dt>
            <dd>{{ card.address || 'Нет данных' }}</dd>
          </div>
          <div class="spec-card">
            <dt>Тип объекта</dt>
            <dd>{{ card.type_name || 'Нет данных' }}</dd>
          </div>
          <div class="spec-card">
            <dt>Площадь и этажность</dt>
            <dd>{{ number(card.area_m2) }} м² · {{ card.floors ?? '—' }} эт.</dd>
          </div>
          <div class="spec-card">
            <dt>Категория / НДС</dt>
            <dd>{{ card.consumer_category }} · {{ card.includes_vat ? 'с НДС' : 'без НДС' }}</dd>
          </div>
          <div class="spec-card">
            <dt>Ответственные</dt>
            <dd>
              <span>{{ card.employee_name || 'Сотрудник не указан' }}</span>
              <small v-if="card.manager_name">Руководитель: {{ card.manager_name }}</small>
            </dd>
          </div>
        </dl>

        <CustomFields :key="branchID" :branch="branchID" :role="role" :definitions="catalog?.custom_fields" />

        <div class="card-subgrid">
          <section class="sub-box" aria-label="Режим работы">
            <h3>Режим работы</h3>
            <dl v-if="card.opening_hours.length" class="opening-hours">
              <div v-for="day in card.opening_hours" :key="day.iso_weekday">
                <dt>{{ weekdays[day.iso_weekday - 1] }}</dt>
                <dd>{{ day.opens_at ? `${day.opens_at}–${day.closes_at}` : 'Выходной' }}</dd>
              </div>
            </dl>
            <p v-else class="muted">Режим работы не указан.</p>
          </section>

          <section class="sub-box" aria-label="Оборудование">
            <h3>Оборудование <span v-if="card.equipment.length" class="count-pill">{{ card.equipment.length }}</span></h3>
            <ul v-if="card.equipment.length" class="branch-equipment">
              <li v-for="item in card.equipment" :key="item.equipment_id">
                <div>
                  <strong>{{ item.label }}</strong>
                  <small>{{ item.type_name }}</small>
                </div>
                <Tag
                  :value="item.active ? 'Активно' : 'Неактивно'"
                  :severity="item.active ? 'success' : 'secondary'"
                />
              </li>
            </ul>
            <p v-else class="muted">Сведения об оборудовании отсутствуют.</p>
          </section>
        </div>
      </template>
      <p v-else class="muted" role="status">Загружается карточка…</p>

      <section class="branch-photos" aria-label="Фотографии отделения">
        <div class="toolbar">
          <h3>Фотографии <span v-if="photos.length" class="count-pill">{{ photos.length }}</span></h3>
          <label v-if="canEditPhotos()" class="upload-inline">
            <span>Добавить фото (до 5 МБ)</span>
            <input
              type="file"
              accept="image/jpeg,image/png,image/webp"
              :disabled="busy"
              @change="choosePhoto"
            />
          </label>
        </div>
        <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
        <div v-if="photos.length" class="photos-grid">
          <figure v-for="p in photos" :key="p.photo_id" class="photo-card">
            <button
              v-if="previews[p.photo_id]"
              type="button"
              class="photo-preview-btn"
              :aria-label="`Открыть фото ${p.filename}`"
              @click="lightboxPhoto = p"
            >
              <img :src="previews[p.photo_id]" :alt="p.filename" />
            </button>
            <div v-else class="photo-placeholder">Загрузка…</div>
            <figcaption>
              <small>{{ p.filename }}</small>
              <button v-if="canEditPhotos()" class="link" :disabled="busy" @click="removePhoto(p.photo_id)">Удалить</button>
            </figcaption>
          </figure>
        </div>
        <p v-else-if="!error" class="muted">Фотографии отделения пока не загружены.</p>
      </section>
    </section>
  </div>

  <Dialog
    :visible="!!lightboxPhoto"
    modal
    :header="lightboxPhoto?.filename || 'Фотография отделения'"
    :style="{ width: 'min(760px, 94vw)' }"
    @update:visible="lightboxPhoto = null"
  >
    <img
      v-if="lightboxPhoto && previews[lightboxPhoto.photo_id]"
      :src="previews[lightboxPhoto.photo_id]"
      :alt="lightboxPhoto.filename"
      class="lightbox-img"
    />
  </Dialog>

  <div v-if="canAdminister" class="panel demo-reset-panel">
    <div class="toolbar">
      <div>
        <h2>Демонстрационный пример</h2>
        <p class="muted">
          Возвращает показания отделений А, Б и трёх демо-аналогов к исходным значениям и удаляет их заявки. История исправлений показаний сохраняется.
        </p>
      </div>
      <Button
        label="Сбросить демо-данные"
        severity="secondary"
        outlined
        :disabled="busy"
        @click="resetDemo"
      />
    </div>
    <p v-if="resetStatus" class="notice notice-info" role="status">{{ resetStatus }}</p>
  </div>
</template>

<style scoped>
.registry-layout {
  display: grid;
  grid-template-columns: minmax(310px, 0.96fr) minmax(0, 1.34fr);
  align-items: start;
  gap: 18px;
}
.registry-list-panel {
  container-type: inline-size;
}
.registry-filters {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 12px;
  margin-bottom: 14px;
}
@container (max-width: 320px) {
  .registry-filters {
    grid-template-columns: minmax(0, 1fr);
  }
}
.registry-filters label {
  margin: 0;
}
.filter-search {
  grid-column: 1 / -1;
}
.filter-search :deep(input) {
  width: 100%;
}
.count-pill {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 24px;
  height: 22px;
  padding: 0 7px;
  border-radius: 999px;
  background: var(--blue-soft);
  color: var(--accent);
  font-size: 12px;
  font-weight: 700;
  vertical-align: middle;
}
.branch-list {
  display: grid;
  gap: 8px;
  max-height: 36rem;
  overflow-y: auto;
  padding-right: 2px;
}
.branch-item {
  display: grid;
  gap: 4px;
  width: 100%;
  padding: 10px 13px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface);
  color: var(--ink);
  text-align: start;
  cursor: pointer;
  transition: border-color .15s ease, background .15s ease;
}
.branch-item:hover {
  border-color: #93a9ff;
  background: var(--surface-tint);
}
.branch-item.selected {
  border-color: var(--action);
  background: var(--blue-selected);
}
.branch-item-top {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}
.branch-item-top strong {
  font-size: 13.5px;
  font-weight: 650;
  line-height: 1.3;
  min-width: 0;
}
.branch-item-sub {
  display: grid;
  gap: 2px;
  min-width: 0;
}
.branch-meta-line,
.branch-address-line {
  display: block;
  font-size: 12px;
  line-height: 1.35;
  color: var(--muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.branch-code {
  flex: 0 0 auto;
  padding: 2px 7px;
  border-radius: 6px;
  background: var(--surface-soft);
  color: var(--muted);
  font-size: 11px;
  font-weight: 600;
}
.branch-item.selected .branch-code {
  background: rgba(255, 255, 255, .8);
  color: var(--accent);
}
.card-header {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px 18px;
  padding-bottom: 14px;
  border-bottom: 1px solid var(--stroke);
}
.card-eyebrow {
  margin-bottom: 4px;
}
.card-header h2 {
  margin: 0;
}
.branch-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.branch-details {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
  margin: 16px 0;
}
.spec-card {
  padding: 11px 13px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface-soft);
}
.branch-address {
  grid-column: 1 / -1;
}
.spec-card dt {
  font-size: 12px;
  font-weight: 600;
  color: var(--muted);
  margin-bottom: 3px;
}
dd {
  margin: 0;
  font-size: 14px;
}
.card-subgrid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  margin: 14px 0;
}
.sub-box {
  padding: 14px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface);
}
.sub-box h3 {
  margin: 0 0 10px;
  font-size: 15px;
}
.opening-hours {
  margin: 0;
}
.opening-hours div {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  padding: 4px 0;
  border-bottom: 1px dashed var(--stroke);
  font-size: 13.5px;
}
.opening-hours div:last-child {
  border-bottom: 0;
}
.opening-hours dt {
  color: var(--muted);
}
.branch-equipment {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 8px;
}
.branch-equipment li {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 9px;
  background: var(--surface-soft);
  font-size: 13.5px;
}
.branch-photos {
  margin-top: 16px;
  padding-top: 16px;
  border-top: 1px solid var(--stroke);
}
.branch-photos h3 {
  margin: 0;
}
.upload-inline {
  margin: 0;
  font-size: 12.5px;
}
.photo-preview-btn {
  display: block;
  width: 100%;
  padding: 0;
  border: 0;
  background: transparent;
  cursor: zoom-in;
}
.photo-placeholder {
  height: 144px;
  display: grid;
  place-items: center;
  color: var(--muted);
  font-size: 13px;
}
.lightbox-img {
  display: block;
  width: 100%;
  max-height: 75vh;
  object-fit: contain;
  border-radius: 10px;
}
.mobile-back-btn {
  display: none;
  margin-bottom: 12px;
}
.demo-reset-panel .toolbar {
  margin-bottom: 0;
}
.demo-reset-panel p {
  margin: 4px 0 0;
}
.muted {
  color: var(--muted);
  font-size: 13.5px;
}
@media (max-width: 900px) {
  .registry-layout {
    grid-template-columns: 1fr;
  }
  .registry-layout .registry-card-panel {
    display: none;
  }
  .registry-layout.mobile-card-active .registry-list-panel {
    display: none;
  }
  .registry-layout.mobile-card-active .registry-card-panel {
    display: block;
  }
  .mobile-back-btn {
    display: inline-flex;
  }
  .branch-list {
    max-height: min(60vh, 30rem);
  }
}
@media (max-width: 640px) {
  .registry-filters,
  .branch-details,
  .card-subgrid {
    grid-template-columns: 1fr;
  }
}
</style>
