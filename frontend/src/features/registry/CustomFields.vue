<script setup>
import { computed, ref, watch } from 'vue'
import { api, branchPath } from '../../api'
const props = defineProps(['branch', 'role', 'definitions'])
const fields = ref([]),
  loading = ref(false),
  error = ref(''),
  status = ref('')
const editing = ref(''),
  draft = ref(null),
  saving = ref(false)
const expanded = ref(false)
const showEmpty = ref(false)
const canEdit = computed(() =>
  ['employee', 'branch_manager', 'admin'].includes(props.role),
)
const filled = computed(
  () => fields.value.filter((f) => f.value !== null).length,
)
const visibleFields = computed(() => showEmpty.value || !filled.value
  ? fields.value
  : fields.value.filter(field => field.value !== null || field.field_id === editing.value))
watch(
  [() => props.branch, () => props.definitions],
  async ([branch], [prevBranch] = [], onCleanup) => {
    const controller = new AbortController()
    onCleanup(() => controller.abort())
    const branchChanged = branch !== prevBranch
    if (branchChanged) {
      fields.value = []
      editing.value = ''
      draft.value = null
      error.value = ''
      status.value = ''
      showEmpty.value = false
    }
    if (!branch) return
    loading.value = branchChanged || !fields.value.length
    try {
      const loaded = await api(branchPath(branch) + '/custom-fields', {
        signal: controller.signal,
      })
      fields.value = loaded
      if (branchChanged) {
        expanded.value = loaded.some((f) => f.value !== null)
      } else if (editing.value && !loaded.some((f) => f.field_id === editing.value)) {
        editing.value = ''
      }
    } catch (e) {
      if (!controller.signal.aborted) {
        error.value = e.message
        expanded.value = true
      }
    } finally {
      if (!controller.signal.aborted) loading.value = false
    }
  },
  { immediate: true },
)
function display(field) {
  if (field.value === null) return 'Не задано'
  if (field.value_type === 'boolean') return field.value ? 'Да' : 'Нет'
  if (field.value_type === 'number') return field.value.replace('.', ',')
  if (field.value_type === 'date')
    return field.value.split('-').reverse().join('.')
  return field.value === '' ? 'Пустой текст' : field.value
}
function edit(field) {
  editing.value = field.field_id
  draft.value = field.value
  error.value = ''
  status.value = ''
}
async function save(field, clear = false) {
  const branch = props.branch
  let value = clear ? null : draft.value
  if (field.value_type === 'number' && typeof value === 'string')
    value = value.trim().replace(',', '.') || null
  if (field.value_type === 'date' && value === '') value = null
  saving.value = true
  error.value = ''
  status.value = ''
  try {
    const saved = await api(
      branchPath(branch) +
        '/custom-fields/' +
        encodeURIComponent(field.field_id),
      { method: 'PUT', body: { value } },
    )
    if (props.branch !== branch) return
    fields.value = fields.value.map((f) =>
      f.field_id === saved.field_id ? saved : f,
    )
    editing.value = ''
    status.value = saved.value === null
      ? 'Значение «' + saved.label + '» очищено.'
      : 'Параметр «' + saved.label + '» сохранён.'
  } catch (e) {
    if (props.branch === branch) error.value = e.message
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <details
    v-if="fields.length || loading || error"
    class="sub-box custom-fields"
    :open="expanded"
    @toggle="expanded = $event.target.open"
  >
    <summary>
      Дополнительные параметры
      <span v-if="fields.length">(заполнено {{ filled }} из {{ fields.length }})</span>
    </summary>
    <p v-if="loading" role="status">Загружаю параметры…</p>
    <p v-if="error" role="alert" class="notice notice-error">{{ error }}</p>
    <p v-if="status" role="status" class="notice">{{ status }}</p>
    <label v-if="filled && filled < fields.length" class="empty-toggle">
      <input v-model="showEmpty" type="checkbox" />
      Показать незаполненные ({{ fields.length - filled }})
    </label>
    <dl>
      <div
        v-for="field in visibleFields"
        :key="field.field_id"
        class="custom-field-row"
      >
        <dt>{{ field.label }}</dt>
        <dd v-if="editing !== field.field_id">
          <span :class="{ muted: field.value === null }">{{
            display(field)
          }}</span>
          <button
            v-if="canEdit"
            type="button"
            class="quiet-button"
            :disabled="saving"
            :aria-label="'Изменить параметр ' + field.label"
            @click="edit(field)"
          >
            Изменить
          </button>
        </dd>
        <dd v-else>
          <form @submit.prevent="save(field)">
            <label :for="'custom-' + field.field_id">Новое значение</label>
            <textarea
              v-if="field.value_type === 'text'"
              :id="'custom-' + field.field_id"
              v-model="draft"
              rows="2"
              maxlength="4000"
              :disabled="saving"
            />
            <select
              v-else-if="field.value_type === 'boolean'"
              :id="'custom-' + field.field_id"
              v-model="draft"
              :disabled="saving"
            >
              <option :value="null">Не задано</option>
              <option :value="true">Да</option>
              <option :value="false">Нет</option>
            </select>
            <input
              v-else
              :id="'custom-' + field.field_id"
              v-model="draft"
              :type="field.value_type === 'date' ? 'date' : 'text'"
              :inputmode="field.value_type === 'number' ? 'decimal' : undefined"
              :placeholder="
                field.value_type === 'number' ? 'Например: 3,25' : undefined
              "
              :disabled="saving"
            />
            <div class="custom-field-actions">
              <button type="submit" :disabled="saving">Сохранить</button>
              <button
                v-if="field.value !== null"
                type="button"
                class="quiet-button"
                :disabled="saving"
                @click="save(field, true)"
              >
                Очистить значение
              </button>
              <button
                type="button"
                class="quiet-button"
                :disabled="saving"
                @click="editing = ''"
              >
                Отмена
              </button>
            </div>
          </form>
        </dd>
      </div>
    </dl>
  </details>
</template>
<style scoped>
.custom-fields {
  margin-block: 16px;
}
.custom-fields summary {
  cursor: pointer;
  font-weight: 500;
  padding: 8px 0;
}
.empty-toggle { display: flex; align-items: center; gap: 8px; min-height: 40px; font-size: 13px; margin: 12px 0; cursor: pointer; }
.custom-field-row {
  padding: 12px 0;
  border-bottom: 1px solid var(--stroke);
}
.custom-field-row:last-child {
  border-bottom: 0;
}
.custom-field-row dt {
  font-size: 13px;
  color: var(--muted);
  margin-bottom: 8px;
}
.custom-field-row dd {
  margin: 0;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
  display: flex;
  align-items: start;
  justify-content: space-between;
  gap: 12px;
}
.custom-field-row form {
  width: 100%;
  white-space: normal;
}
.custom-field-row label {
  display: block;
  font-size: 12px;
}
.custom-field-row input,
.custom-field-row textarea,
.custom-field-row select {
  width: 100%;
  min-width: 0;
  margin: 4px 0 8px;
}
.custom-field-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.custom-field-row button {
  min-height: 40px;
}
</style>
