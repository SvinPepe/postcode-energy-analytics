<script setup>
import { computed, onMounted, ref } from 'vue'
import Button from 'primevue/button'
import { api, unitLabel } from '../../api'

const props = defineProps(['regions', 'resources'])
const items = ref([])
const editing = ref('')
const loading = ref(true)
const loadError = ref('')
const saving = ref(false)
const error = ref('')
const status = ref('')

function toDraft(tariff = {}) {
  return {
    tariff_id: tariff.tariff_id || '',
    region_id: tariff.region_id || '77',
    resource_id: tariff.resource_id || 'water',
    consumer_category: tariff.consumer_category || 'Прочие потребители',
    includes_vat: tariff.includes_vat ?? false,
    valid_from: tariff.valid_from || '',
    valid_until: tariff.valid_until || '',
    rate_rub_per_unit: tariff.rate_rub_per_unit || '',
    source: tariff.source || '',
  }
}

const draft = ref(toDraft())
const unit = computed(() => {
  const resource = props.resources.find((item) => item.resource_id === draft.value.resource_id)
  return unitLabel(resource?.unit_label || resource?.unit, resource?.resource_id)
})

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    items.value = await api('/admin/tariffs')
  } catch (e) {
    loadError.value = e.message
  } finally {
    loading.value = false
  }
}

function selectTariff() {
  draft.value = toDraft(items.value.find((tariff) => tariff.tariff_id === editing.value))
  status.value = ''
  error.value = ''
}

async function save() {
  const { tariff_id, ...body } = draft.value
  body.rate_rub_per_unit = body.rate_rub_per_unit.trim().replace(',', '.')
  if (!editing.value) body.tariff_id = tariff_id
  const path = '/admin/tariffs' + (editing.value ? '/' + encodeURIComponent(editing.value) : '')
  error.value = ''
  status.value = ''
  saving.value = true
  try {
    const saved = await api(path, { method: editing.value ? 'PUT' : 'POST', body })
    items.value = [...items.value.filter((tariff) => tariff.tariff_id !== saved.tariff_id), saved]
      .sort((a, b) =>
        a.region_id.localeCompare(b.region_id, 'ru', { numeric: true }) ||
        a.resource_id.localeCompare(b.resource_id, 'ru') ||
        a.valid_from.localeCompare(b.valid_from) ||
        a.tariff_id.localeCompare(b.tariff_id, 'ru'),
      )
    editing.value = saved.tariff_id
    draft.value = toDraft(saved)
    status.value = 'Тариф сохранён.'
  } catch (e) {
    error.value = e.message
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="panel admin-panel">
    <h2>Тарифы</h2>
    <p v-if="loading" role="status">Загрузка тарифов…</p>
    <template v-else-if="loadError">
      <p role="alert">{{ loadError }}</p>
      <Button label="Повторить" type="button" @click="load" />
    </template>
    <form v-else @submit.prevent="save">
      <fieldset :disabled="saving">
        <div class="admin-grid">
          <label>Тариф
            <select v-model="editing" @change="selectTariff">
              <option value="">Новый тариф</option>
              <option v-for="item in items" :key="item.tariff_id" :value="item.tariff_id">
                {{ item.tariff_id }} · {{ item.rate_rub_per_unit }} ₽/{{ unitLabel(item.unit, item.resource_id) }}
              </option>
            </select>
          </label>
        </div>
        <div class="admin-section admin-grid">
          <label>Код тарифа <input v-model.trim="draft.tariff_id" :readonly="!!editing" maxlength="128" required /></label>
          <label>Регион
            <select v-model="draft.region_id" required>
              <option v-for="region in regions" :key="region.id" :value="region.id">{{ region.name }} · {{ region.id }}</option>
            </select>
          </label>
          <label>Ресурс
            <select v-model="draft.resource_id" required>
              <option v-for="resource in resources" :key="resource.resource_id" :value="resource.resource_id">{{ resource.name }} · {{ unitLabel(resource.unit_label || resource.unit, resource.resource_id) }}</option>
            </select>
          </label>
          <label>Ставка, ₽/{{ unit }} <input v-model.trim="draft.rate_rub_per_unit" inputmode="decimal" required /></label>
          <label>Категория потребителя <input v-model.trim="draft.consumer_category" required /></label>
          <label class="admin-check"><input v-model="draft.includes_vat" type="checkbox" /> НДС включён</label>
          <label>Первый день действия <input v-model="draft.valid_from" type="date" required /></label>
          <label>Первый день после окончания <input v-model="draft.valid_until" type="date" required /></label>
          <label class="admin-wide">Источник тарифа <input v-model.trim="draft.source" required /></label>
        </div>
        <div class="admin-actions"><Button label="Сохранить тариф" type="submit" :loading="saving" /></div>
      </fieldset>
    </form>
    <p v-if="status" class="admin-result" role="status">{{ status }}</p>
    <p v-if="error" role="alert">{{ error }}</p>
  </div>
</template>
