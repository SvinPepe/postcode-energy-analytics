<script setup>
import { computed, ref } from 'vue'
import Button from 'primevue/button'
import { api } from '../../api'

const props = defineProps(['catalog', 'refreshDirectory'])
const catalogs = [
  ['branch_types', 'Типы отделений'],
  ['equipment_types', 'Типы оборудования'],
  ['resources', 'Ресурсы'],
  ['work_types', 'Виды работ'],
]
const kind = ref(catalogs[0][0])
const editing = ref('')
const saving = ref(false)
const error = ref('')
const status = ref('')
const rows = computed(() => props.catalog[kind.value])
const isResource = computed(() => kind.value === 'resources')
const entryID = (row) => row.resource_id || row.id
const draft = ref({})

function selectEntry() {
  const row = rows.value.find((item) => entryID(item) === editing.value)
  draft.value = {
    id: editing.value,
    name: row?.name || '',
    unit: row?.unit || '',
    unit_label: row?.unit_label || '',
    reading_step: row?.reading_step || '',
  }
  error.value = ''
  status.value = ''
}

function selectKind() {
  editing.value = ''
  selectEntry()
}

async function save() {
  const { id, name, unit, unit_label, reading_step } = draft.value
  const body = { name }
  if (!editing.value) body.id = id
  if (isResource.value) {
    Object.assign(body, { unit, unit_label, reading_step: reading_step.trim().replace(',', '.') })
  }
  const path = '/admin/catalog/' + kind.value + (editing.value ? '/' + encodeURIComponent(editing.value) : '')
  error.value = ''
  status.value = ''
  saving.value = true
  try {
    const result = await api(path, { method: editing.value ? 'PUT' : 'POST', body })
    editing.value = id
    await props.refreshDirectory(result)
    const saved = result[kind.value].find((item) => entryID(item) === id)
    if (saved?.unit) draft.value.unit = saved.unit
    status.value = 'Запись сохранена.'
  } catch (e) {
    status.value = ''
    error.value = e.message
  } finally {
    saving.value = false
  }
}

selectEntry()
</script>

<template>
  <form class="panel admin-panel" @submit.prevent="save">
    <h2>Справочники</h2>
    <fieldset :disabled="saving">
      <div class="admin-grid">
        <label>Справочник
          <select v-model="kind" @change="selectKind">
            <option v-for="[key, title] in catalogs" :key="key" :value="key">{{ title }}</option>
          </select>
        </label>
        <label>Запись
          <select v-model="editing" @change="selectEntry">
            <option value="">Новая запись</option>
            <option v-for="row in rows" :key="entryID(row)" :value="entryID(row)">{{ row.name }} · {{ entryID(row) }}</option>
          </select>
        </label>
      </div>
      <div class="admin-section admin-grid">
        <label>Код <input v-model.trim="draft.id" :readonly="!!editing" maxlength="128" required /></label>
        <label>Название <input v-model.trim="draft.name" required /></label>
        <template v-if="isResource">
          <label>Единица измерения <input v-model.trim="draft.unit" :readonly="!!editing" required /></label>
          <label>Подпись единицы <input v-model.trim="draft.unit_label" required /></label>
          <label>Шаг показания <input v-model.trim="draft.reading_step" inputmode="decimal" required /></label>
        </template>
      </div>
      <div class="admin-actions"><Button label="Сохранить запись" type="submit" :loading="saving" /></div>
    </fieldset>
    <p v-if="status" class="admin-result" role="status">{{ status }}</p>
    <p v-if="error" role="alert">{{ error }}</p>
  </form>
</template>
