<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import { api } from '../../api'
import AccessEditor from './AccessEditor.vue'
import BranchEditor from './BranchEditor.vue'
import CatalogEditor from './CatalogEditor.vue'
import TariffEditor from './TariffEditor.vue'
import AISettings from './AISettings.vue'
import CustomFieldEditor from './CustomFieldEditor.vue'
import './admin.css'

const props = defineProps(['branches', 'catalog', 'refreshDirectory'])
const emit = defineEmits(['openBranch'])
const panels = [
  ['branches', 'Объекты'],
  ['access', 'Доступ'],
  ['catalog', 'Справочники'],
  ['fields', 'Параметры'],
  ['tariffs', 'Тарифы'],
  ['ai', 'ИИ'],
]
const panel = ref('branches')
const users = ref([])
const loading = ref(false)
const error = ref('')

const regions = computed(() => {
  const options = new Map([['77', 'Москва']])
  for (const { id, name } of props.catalog?.regions || []) options.set(id, name)
  for (const branch of props.branches) {
    if (!options.has(branch.region_id)) {
      options.set(branch.region_id, branch.region_name || `Регион ${branch.region_id}`)
    }
  }
  return [...options]
    .sort(([a], [b]) => a.localeCompare(b, 'ru', { numeric: true }))
    .map(([id, name]) => ({ id, name }))
})

let usersLoadSeq = 0

async function loadUsers() {
  const seq = ++usersLoadSeq
  loading.value = true
  error.value = ''
  try {
    const list = await api('/admin/users')
    if (seq === usersLoadSeq) users.value = list
  } catch (e) {
    if (seq === usersLoadSeq) error.value = e.message
  } finally {
    if (seq === usersLoadSeq) loading.value = false
  }
}

function updateUser(saved) {
  users.value = users.value.map((user) => user.user_id === saved.user_id ? saved : user)
}

onMounted(loadUsers)
watch(panel, (value) => {
  if (value === 'access' || (value === 'branches' && error.value)) loadUsers()
})
</script>

<template>
  <section class="admin-workspace" aria-label="Управление объектами">
    <nav class="admin-tabs" aria-label="Разделы администрирования">
      <button
        v-for="[id, label] in panels"
        :key="id"
        type="button"
        :aria-current="panel === id ? 'page' : undefined"
        @click="panel = id"
      >{{ label }}</button>
    </nav>

    <template v-if="panel === 'branches' || panel === 'access'">
      <div v-if="loading" class="panel" role="status">Загрузка пользователей…</div>
      <div v-else-if="error" class="panel">
        <p role="alert">{{ error }}</p>
        <Button label="Повторить" type="button" @click="loadUsers" />
      </div>
      <BranchEditor
        v-else-if="panel === 'branches'"
        :branches="branches"
        :catalog="catalog"
        :regions="regions"
        :users="users"
        :refresh-directory="refreshDirectory"
        @open-branch="emit('openBranch', $event)"
      />
      <AccessEditor v-else :branches="branches" :users="users" @saved="updateUser" />
    </template>
    <CatalogEditor
      v-else-if="panel === 'catalog'"
      :catalog="catalog"
      :refresh-directory="refreshDirectory"
    />
    <AISettings v-else-if="panel === 'ai'" />
    <CustomFieldEditor v-else-if="panel === 'fields'" :catalog="catalog" :refresh-directory="refreshDirectory" />
    <TariffEditor v-else :regions="regions" :resources="catalog.resources" />
  </section>
</template>
