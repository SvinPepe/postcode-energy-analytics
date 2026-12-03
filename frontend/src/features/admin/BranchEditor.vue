<script setup>
import { computed, ref } from 'vue'
import Button from 'primevue/button'
import { api, branchPath } from '../../api'
import BranchMeters from './BranchMeters.vue'

const props = defineProps(['branches', 'catalog', 'regions', 'users', 'refreshDirectory'])
const emit = defineEmits(['openBranch'])
const weekdays = ['Понедельник', 'Вторник', 'Среда', 'Четверг', 'Пятница', 'Суббота', 'Воскресенье']
const editing = ref('')
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const status = ref('')
const employees = computed(() => props.users.filter((user) => user.role === 'employee'))
const managers = computed(() => props.users.filter((user) => user.role === 'branch_manager'))
const userLabel = (user) => (user.display_name === user.login ? user.login : `${user.display_name} · ${user.login}`)
let nextEquipmentKey = 0

function toDraft(card = {}) {
  const schedule = card.opening_hours || []
  return {
    branch_id: card.branch_id || '',
    name: card.name || '',
    region_id: card.region_id || '77',
    area_m2: card.area_m2 || '',
    type_id: card.type_id || '',
    address: card.address || '',
    floors: card.floors ?? '',
    employee_user_id: card.employee_user_id || '',
    manager_user_id: card.manager_user_id || '',
    consumer_category: card.consumer_category || 'Прочие потребители',
    includes_vat: card.includes_vat ?? false,
    hasHours: schedule.length > 0,
    hours: weekdays.map((_, index) => {
      const day = schedule.find((item) => item.iso_weekday === index + 1)
      return {
        iso_weekday: index + 1,
        opens_at: day?.opens_at || '09:00',
        closes_at: day?.closes_at || '18:00',
        closed: !day?.opens_at,
      }
    }),
    equipment: (card.equipment || []).map((item) => ({ ...item, saved: true, _key: ++nextEquipmentKey })),
  }
}

const draft = ref(toDraft())

async function loadBranch() {
  error.value = ''
  status.value = ''
  if (!editing.value) {
    draft.value = toDraft()
    return
  }
  loading.value = true
  draft.value = null
  try {
    draft.value = toDraft(await api('/admin' + branchPath(editing.value)))
  } catch (e) {
    error.value = e.message
  } finally {
    loading.value = false
  }
}

function addEquipment() {
  draft.value.equipment.push({
    equipment_id: '', equipment_type: '', label: '', active: true, saved: false, _key: ++nextEquipmentKey,
  })
}

async function save() {
  const {
    branch_id, floors, employee_user_id, manager_user_id, area_m2, hours, hasHours, equipment, ...fields
  } = draft.value
  const body = {
    ...fields,
    area_m2: area_m2.trim().replace(',', '.'),
    floors: floors === '' ? null : floors,
    employee_user_id: employee_user_id || null,
    manager_user_id: manager_user_id || null,
    equipment: equipment.map(({ saved, _key, ...item }) => item),
  }
  if (hasHours) {
    body.opening_hours = hours.map(({ closed, iso_weekday, opens_at, closes_at }) => ({
      iso_weekday,
      opens_at: closed ? null : opens_at,
      closes_at: closed ? null : closes_at,
    }))
  }
  if (!editing.value) body.branch_id = branch_id
  error.value = ''
  status.value = ''
  saving.value = true
  try {
    const saved = await api(editing.value ? '/admin' + branchPath(editing.value) : '/admin/branches', {
      method: editing.value ? 'PUT' : 'POST',
      body,
    })
    editing.value = saved.branch_id
    draft.value = toDraft(saved)
    await props.refreshDirectory()
    status.value = 'Карточка сохранена.'
  } catch (e) {
    status.value = ''
    error.value = e.message
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="panel admin-panel">
    <h2>Карточка объекта</h2>
    <div class="admin-grid">
      <label>Объект
        <select v-model="editing" :disabled="loading || saving" @change="loadBranch">
          <option value="">Новый объект</option>
          <option v-for="branch in branches" :key="branch.branch_id" :value="branch.branch_id">
            {{ branch.name }} · {{ branch.branch_id }}
          </option>
        </select>
      </label>
    </div>
    <p v-if="loading" role="status">Загрузка карточки…</p>
    <form v-else-if="draft" @submit.prevent="save">
      <fieldset :disabled="saving">
        <div class="admin-grid">
          <label>Код объекта <input v-model.trim="draft.branch_id" :readonly="!!editing" maxlength="128" required /></label>
          <label>Название <input v-model.trim="draft.name" required /></label>
          <label>Регион
            <select v-model="draft.region_id" required>
              <option v-for="region in regions" :key="region.id" :value="region.id">{{ region.name }} · {{ region.id }}</option>
            </select>
          </label>
          <label>Тип объекта
            <select v-model="draft.type_id">
              <option value="">Без типа</option>
              <option v-for="type in catalog.branch_types" :key="type.id" :value="type.id">{{ type.name }}</option>
            </select>
          </label>
          <label>Площадь, м² <input v-model.trim="draft.area_m2" inputmode="decimal" required /></label>
          <label>Этажность <input v-model="draft.floors" type="number" min="1" max="2147483647" step="1" /></label>
          <label class="admin-wide">Адрес <input v-model.trim="draft.address" /></label>
          <label>Ответственный сотрудник
            <select v-model="draft.employee_user_id">
              <option value="">Не назначен</option>
              <option v-for="user in employees" :key="user.user_id" :value="user.user_id">{{ userLabel(user) }}</option>
            </select>
          </label>
          <label>Руководитель
            <select v-model="draft.manager_user_id">
              <option value="">Не назначен</option>
              <option v-for="user in managers" :key="user.user_id" :value="user.user_id">{{ userLabel(user) }}</option>
            </select>
          </label>
          <label>Категория потребителя <input v-model.trim="draft.consumer_category" required /></label>
        </div>
        <label class="admin-check"><input v-model="draft.includes_vat" type="checkbox" /> НДС включён в тариф</label>

        <div class="admin-section">
          <h3>График работы</h3>
          <Button v-if="!draft.hasHours" label="Указать график" type="button" severity="secondary" @click="draft.hasHours = true" />
          <div v-else class="admin-days">
            <div v-for="(day, index) in draft.hours" :key="day.iso_weekday" class="admin-day" role="group" :aria-label="weekdays[index]">
              <strong>{{ weekdays[index] }}</strong>
              <label class="admin-check"><input v-model="day.closed" type="checkbox" /> Выходной</label>
              <div v-if="!day.closed" class="admin-day-times">
                <label>С <input v-model="day.opens_at" type="time" required /></label>
                <label>До <input v-model.trim="day.closes_at" placeholder="ЧЧ:ММ" pattern="(?:[01][0-9]|2[0-3]):[0-5][0-9]|24:00" required /></label>
              </div>
            </div>
          </div>
        </div>

        <div class="admin-section">
          <h3>Оборудование</h3>
          <div v-for="(item, index) in draft.equipment" :key="item._key" class="admin-grid admin-equipment">
            <label>Код оборудования <input v-model.trim="item.equipment_id" :readonly="item.saved" maxlength="128" required /></label>
            <label>Тип оборудования
              <select v-model="item.equipment_type" required>
                <option value="" disabled>Выберите тип</option>
                <option v-for="type in catalog.equipment_types" :key="type.id" :value="type.id">{{ type.name }}</option>
              </select>
            </label>
            <label>Название оборудования <input v-model.trim="item.label" required /></label>
            <label class="admin-check"><input v-model="item.active" type="checkbox" /> В эксплуатации</label>
            <button v-if="!item.saved" class="link" type="button" @click="draft.equipment.splice(index, 1)">Убрать строку</button>
          </div>
          <Button label="Добавить оборудование" type="button" severity="secondary" @click="addEquipment" />
        </div>
        <div class="admin-actions">
          <Button label="Сохранить карточку" type="submit" :loading="saving" />
          <button v-if="editing" class="link" type="button" @click="emit('openBranch', editing)">Открыть карточку и фото</button>
        </div>
      </fieldset>
    </form>
    <p v-if="status" class="admin-result" role="status">{{ status }}</p>
    <p v-if="error" role="alert">{{ error }}</p>
    <BranchMeters
      v-if="editing && draft && !loading"
      :key="editing"
      :branch="editing"
      :resources="catalog.resources"
    />
  </div>
</template>
