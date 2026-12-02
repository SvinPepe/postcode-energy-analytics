<script setup>
import { computed, onMounted, ref } from 'vue'
import Button from 'primevue/button'
import { api, branchPath, unitLabel } from '../../api'

const props = defineProps(['branch', 'resources'])
const installed = ref([])
const resourceID = ref('')
const meterID = ref('')
const loading = ref(true)
const saving = ref(false)
const loadError = ref('')
const saveError = ref('')
const status = ref('')
const path = branchPath(props.branch)

const available = computed(() => props.resources.filter(
  (resource) => !installed.value.some((item) => item.resource_id === resource.resource_id),
))
const selected = computed(() => available.value.find((item) => item.resource_id === resourceID.value))

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    installed.value = await api(path + '/metering/resources')
  } catch (e) {
    loadError.value = e.message
  } finally {
    loading.value = false
  }
}

async function register() {
  const resource = selected.value
  if (!resource || saving.value) return
  saving.value = true
  saveError.value = ''
  status.value = ''
  try {
    const saved = await api('/admin' + path + '/meters', {
      method: 'POST',
      body: { meter_id: meterID.value, resource_id: resource.resource_id },
    })
    installed.value = [...installed.value, resource]
    meterID.value = ''
    resourceID.value = ''
    status.value = `Прибор ${saved.meter_id} добавлен. Показания можно внести в разделе «Учёт».`
  } catch (e) {
    saveError.value = e.message
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <section class="admin-section" aria-label="Приборы учёта">
    <h3>Приборы учёта</h3>
    <p v-if="loading" role="status">Загрузка ресурсов…</p>
    <div v-else-if="loadError">
      <p role="alert">{{ loadError }}</p>
      <Button label="Повторить загрузку" type="button" size="small" @click="load" />
    </div>
    <template v-else>
      <p v-if="installed.length">Приборы уже есть для следующих ресурсов: {{ installed.map((item) => item.name).join(', ') }}.</p>
      <form v-if="available.length" @submit.prevent="register">
        <fieldset :disabled="saving">
          <div class="admin-grid">
            <label>Ресурс для нового прибора
              <select v-model="resourceID" required>
                <option value="" disabled>Выберите ресурс</option>
                <option v-for="item in available" :key="item.resource_id" :value="item.resource_id">
                  {{ item.name }} · {{ unitLabel(item.unit_label || item.unit, item.resource_id) }}
                </option>
              </select>
            </label>
            <label>Код прибора <input v-model.trim="meterID" maxlength="128" required /></label>
          </div>
          <div class="admin-actions">
            <Button label="Добавить прибор" type="submit" :loading="saving" />
          </div>
        </fieldset>
      </form>
      <p v-if="status" class="admin-result" role="status">{{ status }}</p>
      <p v-if="saveError" role="alert">{{ saveError }}</p>
    </template>
  </section>
</template>
