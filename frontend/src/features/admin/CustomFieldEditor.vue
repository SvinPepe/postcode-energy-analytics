<script setup>
import { computed, ref } from 'vue'
import { api } from '../../api'
const props = defineProps(['catalog', 'refreshDirectory'])
const definitions = computed(() => props.catalog?.custom_fields || [])
const types = {
  text: 'Текст',
  number: 'Число',
  date: 'Дата',
  boolean: 'Да или нет',
}
const editing = ref(''),
  draft = ref({ id: '', label: '', value_type: 'text' })
const saving = ref(false),
  error = ref(''),
  status = ref('')
function selectEntry() {
  const field = definitions.value.find((f) => f.field_id === editing.value)
  draft.value = {
    id: field?.field_id || '',
    label: field?.label || '',
    value_type: field?.value_type || 'text',
  }
  error.value = ''
  status.value = ''
}
async function save() {
  saving.value = true
  error.value = ''
  status.value = ''
  try {
    const body = {
      label: draft.value.label.trim(),
      value_type: draft.value.value_type,
    }
    if (!editing.value) body.field_id = draft.value.id.trim()
    const field = await api(
      '/admin/custom-field-definitions' +
        (editing.value ? '/' + encodeURIComponent(editing.value) : ''),
      { method: editing.value ? 'PUT' : 'POST', body },
    )
    editing.value = field.field_id
    draft.value = {
      id: field.field_id,
      label: field.label,
      value_type: field.value_type,
    }
    status.value =
      'Параметр сохранён. Заполнить значение можно в карточке объекта.'
    try {
      await props.refreshDirectory()
    } catch (e) {
      error.value =
        'Параметр сохранён, но справочник не обновился: ' + e.message
    }
  } catch (e) {
    error.value = e.message
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <form class="panel admin-panel" @submit.prevent="save">
    <h2>Параметры объектов</h2>
    <p class="muted">
      Добавьте сведения, которых не хватает в стандартной карточке. Определение
      общее, значение заполняется отдельно для каждого объекта.
    </p>
    <fieldset :disabled="saving">
      <label
        >Параметр
        <select v-model="editing" @change="selectEntry">
          <option value="">Новый параметр</option>
          <option
            v-for="field in definitions"
            :key="field.field_id"
            :value="field.field_id"
          >
            {{ field.label }} ({{ types[field.value_type] }})
          </option>
        </select>
      </label>
      <div class="admin-grid admin-section">
        <label
          >Код для импорта<input
            v-model.trim="draft.id"
            :readonly="!!editing"
            :pattern="editing ? undefined : '[A-Za-z0-9_-][A-Za-z0-9_.-]{0,127}'"
            title="Латинские буквы, цифры, _, - и . (первый символ — не точка)"
            maxlength="128"
            required
            spellcheck="false"
            placeholder="Например: inspection_date"
        /></label>
        <label
          >Название в карточке<input
            v-model="draft.label"
            maxlength="160"
            required
            placeholder="Например: Дата осмотра"
        /></label>
        <label
          >Тип значения<select v-model="draft.value_type" :disabled="!!editing">
            <option v-for="(label, id) in types" :key="id" :value="id">
              {{ label }}
            </option>
          </select></label
        >
      </div>
      <p v-if="editing" class="muted">
        Тип существующего параметра сохраняется вместе с его значениями.
        Название можно изменить.
      </p>
      <p v-else class="muted">
        Код: латинские буквы, цифры, <code>_</code>, <code>-</code> и
        <code>.</code> (первый символ — не точка).
      </p>
      <p v-if="error" role="alert" class="notice notice-error">{{ error }}</p>
      <p v-if="status" role="status" class="notice">{{ status }}</p>
      <button type="submit">
        {{ saving ? 'Сохраняю…' : 'Сохранить параметр' }}
      </button>
    </fieldset>
  </form>
</template>
