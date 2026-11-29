<script setup>
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import { api, roles, setCatalog } from './api'
import Registry from './features/registry/Registry.vue'
import Metering from './features/metering/Metering.vue'
import Analytics from './features/analytics/Analytics.vue'
import Operations from './features/operations/Operations.vue'
import Admin from './features/admin/Admin.vue'

const adminSection = 'Администрирование'
const sections = {
  Реестр: Registry,
  Учёт: Metering,
  Аналитика: Analytics,
  Эксплуатация: Operations,
}
const account = ref(null),
  branches = ref([]),
  catalog = ref(null),
  selected = ref(''),
  registryBranch = ref(''),
  section = ref('Реестр')
const login = ref('manager'),
  password = ref(''),
  error = ref(''),
  busy = ref(false)

const subtitle = computed(() => {
  if (section.value === adminSection) return ''
  if (section.value === 'Аналитика')
    return 'Сравнение доступных отделений и ресурсов'
  if (!branches.value.length) return 'Нет доступных отделений'
  if (section.value !== 'Реестр') {
    const active = branches.value.find((b) => b.branch_id === selected.value)
    return active
      ? `Регион ${active.region_id} · ${active.name}`
      : 'Отделение не выбрано'
  }
  const regions = [...new Set(branches.value.map((b) => b.region_id))]
  return regions.length === 1
    ? `Демонстрационные данные · Регион ${regions[0]}`
    : `Доступные отделения · регионов: ${regions.length}`
})

async function load() {
  const [actor, list, nextCatalog] = await Promise.all([
    api('/me'),
    api('/branches'),
    api('/catalog'),
  ])
  updateDirectory(list, nextCatalog)
  account.value = actor
}
function updateDirectory(list, nextCatalog) {
  setCatalog(nextCatalog)
  catalog.value = nextCatalog
  branches.value = list
  if (!list.some((branch) => branch.branch_id === selected.value)) {
    selected.value = list[0]?.branch_id || ''
  }
}
async function refreshDirectory(nextCatalog) {
  const [list, current] = await Promise.all([
    api('/branches'),
    nextCatalog || api('/catalog'),
  ])
  updateDirectory(list, current)
}
function openRegistryCard(id) {
  registryBranch.value = id
  section.value = 'Реестр'
}
watch(section, (next, prev) => {
  if (prev === 'Реестр' && next !== 'Реестр') {
    registryBranch.value = ''
  }
})
async function enter() {
  busy.value = true
  error.value = ''
  try {
    const { data } = await api('/login', {
      method: 'POST',
      body: { login: login.value, password: password.value },
    })
    sessionStorage.setItem('energy.token', data.token)
    await load()
    password.value = ''
  } catch (e) {
    logout()
    error.value = e.message
  } finally {
    busy.value = false
  }
}
function logout() {
  sessionStorage.removeItem('energy.token')
  account.value = null
  branches.value = []
  catalog.value = null
  selected.value = ''
  registryBranch.value = ''
  section.value = 'Реестр'
  error.value = ''
}
function expired() {
  logout()
  error.value = 'Сессия завершена. Войдите снова.'
}
onMounted(async () => {
  window.addEventListener('session-expired', expired)
  if (sessionStorage.getItem('energy.token')) {
    try {
      await load()
    } catch (e) {
      logout()
      error.value = e.message
    }
  }
})
onUnmounted(() => window.removeEventListener('session-expired', expired))
</script>
<template>
  <header>
    <div class="bar">
      <b class="brand"
        ><span class="mark" aria-hidden="true">ϟ</span> Энергоучёт</b
      ><span v-if="account" class="identity"
        >{{ roles[account.role] }}
        <button class="link" @click="logout">Выйти</button></span
      ><span v-else>Почтовые отделения</span>
    </div>
  </header>
  <main v-if="!account" class="login">
    <div class="intro">
      <small>POSTCODE CHALLENGE</small>
      <h1>Энергия почтовых отделений</h1>
      <p>
        Показания, расходы и работы по обслуживанию отделений в одном кабинете.
      </p>
    </div>
    <form class="panel" @submit.prevent="enter">
      <h2>Вход в кабинет</h2>
      <label
        >Логин<InputText
          v-model="login"
          autocomplete="username"
          required /></label
      ><label
        >Пароль<InputText
          v-model="password"
          type="password"
          autocomplete="current-password"
          required
      /></label>
      <p v-if="error" role="alert">{{ error }}</p>
      <Button type="submit" label="Войти" :loading="busy" />
      <details>
        <summary>Тестовые пользователи</summary>
        <p>manager, employee, head, operations, admin</p>
        <p>Локальный пароль по умолчанию <code>PostCode-demo1!</code></p>
      </details>
    </form>
  </main>
  <template v-else
    ><nav aria-label="Разделы">
      <div class="bar tabs">
        <button
          v-for="name in account.can_administer
            ? [...Object.keys(sections), adminSection]
            : Object.keys(sections)"
          :key="name"
          :aria-current="section === name ? 'page' : undefined"
          @click="section = name"
        >
          {{ name }}
        </button>
      </div>
    </nav>
    <main class="workspace">
      <div class="heading">
        <div>
          <small v-if="subtitle">{{ subtitle }}</small>
          <h1>{{ section }}</h1>
        </div>
        <label
          v-if="
            branches.length &&
            !['Реестр', 'Аналитика', adminSection].includes(section)
          "
          >Отделение<select v-model="selected">
            <option
              v-for="b in branches"
              :key="b.branch_id"
              :value="b.branch_id"
            >
              {{ b.name }}
            </option>
          </select></label
        >
      </div>
      <Admin
        v-if="section === adminSection && account.can_administer"
        :branches="branches"
        :catalog="catalog"
        :refresh-directory="refreshDirectory"
        @open-branch="openRegistryCard"
      />
      <div v-else-if="section !== 'Реестр' && !selected" class="panel">
        <p>Нет доступных отделений для выбранного пользователя.</p>
      </div>
      <Analytics
        v-else-if="section === 'Аналитика'"
        :branches="branches"
        :catalog="catalog"
        :scope-id="account.user_id"
        :role="account.role"
        @open="
          (id) => {
            selected = id
            section = 'Учёт'
          }
        "
        @works="
          (id) => {
            selected = id
            section = 'Эксплуатация'
          }
        "
      />
      <component
        v-else
        :is="sections[section]"
        :key="section + selected"
        :branches="branches"
        :branch="selected"
        :initial-branch="registryBranch"
        :can-administer="account.can_administer"
        :role="account.role"
        @open="
          (id) => {
            selected = id
            section = 'Учёт'
          }
        "
        @works="
          (id) => {
            if (id) selected = id
            section = 'Эксплуатация'
          }
        "
      /></main
  ></template>
</template>
