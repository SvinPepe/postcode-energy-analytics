<script setup>
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import { api, authHeaders, roles, setCatalog } from './api'
import Registry from './features/registry/Registry.vue'
import Metering from './features/metering/Metering.vue'
import PhoneCapture from './features/metering/PhoneCapture.vue'
import Analytics from './features/analytics/Analytics.vue'
import Assistant from './features/analytics/AssistantPanel.vue'
import Operations from './features/operations/Operations.vue'
import Admin from './features/admin/Admin.vue'
import SectionIcon from './SectionIcon.vue'
import horizontalLogo from './assets/brand/pochta-ru-logo-horizontal.svg'
import stackedLogo from './assets/brand/pochta-ru-logo-stacked.svg'
import energyOffice from './assets/brand/energy-office.webp'

const adminSection = 'Администрирование'
const analyticsSection = 'Аналитика'
const worksSection = 'Эксплуатация'
const phoneCapture = new URLSearchParams(location.search).has('meter-photo')
const phoneTicket = ref(location.hash.slice(1))
const sections = {
  Реестр: Registry,
  Учёт: Metering,
  [worksSection]: Operations,
}
const roleSections = {
  employee: ['Реестр', 'Учёт'],
  branch_manager: ['Реестр', 'Учёт', analyticsSection, worksSection],
  regional_manager: ['Реестр', 'Учёт', analyticsSection, worksSection],
  operations: ['Реестр', 'Учёт', worksSection],
  admin: ['Реестр', 'Учёт', worksSection],
}
const account = ref(null),
  branches = ref([]),
  catalog = ref(null),
  selected = ref(''),
  registryBranch = ref(''),
  section = ref('Реестр')
const availableSections = computed(() => {
  const visible = roleSections[account.value?.role] ?? ['Реестр']
  return account.value?.can_administer ? [...visible, adminSection] : visible
})
const worksInMenu = computed(() => availableSections.value.includes(worksSection))
const branchWorksView = computed(() => section.value === worksSection && !worksInMenu.value)
const login = ref('manager'),
  password = ref(''),
  error = ref(''),
  busy = ref(false)
const plannedDraft = ref(null)
const operationsRequest = ref(null)
const assistantVisible = ref(false)
const assistantPage = ref({})
const meteringRequest = ref(null)
watch(section, () => { assistantPage.value = {} }, {flush:'sync'})
const assistantContext = computed(() => ({section:section.value, ...assistantPage.value}))
function setAssistantContext(context) { assistantPage.value = context }
function openWork(request) {
  openSection(worksSection, request.branch_id)
  operationsRequest.value = request
}
function preparePlan(draft) {
  plannedDraft.value = draft
  openSection(worksSection, draft.branch_id)
}

const subtitle = computed(() => {
  if (section.value === adminSection) return ''
  if (!branches.value.length) return 'Нет доступных отделений'
  if (section.value === analyticsSection) return 'Сравнение доступных отделений и ресурсов'
  if (section.value === worksSection) return 'Работы и сроки по доступным отделениям'
  if (section.value !== 'Реестр') {
    const active = branches.value.find((b) => b.branch_id === selected.value)
    if (!active) return 'Отделение не выбрано'
    const region = active.region_name || `Регион ${active.region_id}`
    return `${region} · ${active.name}`
  }
  if (branches.value.length === 1) return ''
  const regions = [...new Set(branches.value.map((b) => b.region_id))]
  return regions.length === 1
    ? `Доступные отделения · ${branches.value[0].region_name || `Регион ${regions[0]}`}`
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
  try {
    const saved = JSON.parse(sessionStorage.getItem('energy.navigation.' + actor.user_id) || 'null')
    if (saved && availableSections.value.includes(saved.section)) section.value = saved.section
    if (saved && list.some(b => b.branch_id === saved.branch)) selected.value = saved.branch
  } catch { /* A stale navigation preference must not prevent login. */ }
}
watch([section, selected], () => {
  if (account.value) sessionStorage.setItem('energy.navigation.' + account.value.user_id, JSON.stringify({section:section.value,branch:selected.value}))
})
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
function openSection(name, branchId, sourceContext) {
  if (!availableSections.value.includes(name)) return
  if (branchId) selected.value = branchId
  if (name === 'Учёт') meteringRequest.value = sourceContext || null
  if (name === worksSection && branchId) operationsRequest.value = {branch_id:branchId}
  section.value = name
}
function openBranchWorks(id) {
  selected.value = id
  operationsRequest.value = {branch_id:id}
  section.value = worksSection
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
  // Capture authorization before clearing the browser session. A failed network
  // cleanup must not prevent a local logout.
  if(sessionStorage.getItem('energy.token')) fetch('/api/v1/assistant/conversations',{method:'DELETE',headers:authHeaders(),keepalive:true}).catch(()=>{})
  if(account.value)sessionStorage.removeItem('energy.assistant.'+account.value.user_id)
  assistantVisible.value=false
  if (account.value) sessionStorage.removeItem('energy.navigation.' + account.value.user_id)
  plannedDraft.value = null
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
function updatePhoneTicket() {
  phoneTicket.value = location.hash.slice(1)
}
onMounted(async () => {
  if (phoneCapture) {
    window.addEventListener('hashchange', updatePhoneTicket)
    updatePhoneTicket()
    return
  }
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
onUnmounted(() => {
  window.removeEventListener('hashchange', updatePhoneTicket)
  window.removeEventListener('session-expired', expired)
})
</script>
<template>
  <header class="app-header">
    <div class="app-bar">
      <div class="brand">
        <picture>
          <source media="(max-width: 460px)" :srcset="stackedLogo" />
          <img :src="horizontalLogo" alt="Почта России" width="269" height="39" />
        </picture>
        <span class="brand-name">Энергоучёт</span>
      </div>
      <div v-if="account" class="identity">
        <span class="identity-role">{{ roles[account.role] }}</span>
        <button type="button" class="quiet-button" @click="logout">Выйти</button>
      </div>
    </div>
  </header>

  <PhoneCapture v-if="phoneCapture" :key="phoneTicket" :ticket="phoneTicket" />

  <main v-else-if="!account" class="login">
    <section class="intro" aria-labelledby="intro-heading">
      <h1 id="intro-heading">Энергоучёт почтовых отделений</h1>
      <p>Показания счётчиков, расходы и работы по обслуживанию в одном кабинете.</p>
      <img class="intro-art" :src="energyOffice" alt="" width="1536" height="1024" />
    </section>
    <form class="panel login-form" aria-labelledby="login-heading" @submit.prevent="enter">
      <h2 id="login-heading">Вход в кабинет</h2>
      <label>
        Логин
        <InputText v-model="login" autocomplete="username" required />
      </label>
      <label>
        Пароль
        <InputText v-model="password" type="password" autocomplete="current-password" required />
      </label>
      <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
      <Button class="login-submit" type="submit" label="Войти" :loading="busy" />
      <details class="login-demo">
        <summary>Тестовые пользователи</summary>
        <p>manager, employee, head, operations, admin</p>
        <p>Локальный пароль по умолчанию <code>PostCode-demo1!</code></p>
      </details>
    </form>
  </main>
  <div v-else class="app-shell" :class="{'with-assistant':assistantVisible}">
    <nav class="section-nav" aria-label="Разделы">
      <button
        v-for="name in availableSections"
        :key="name"
        type="button"
        :aria-current="section === name || (branchWorksView && name === 'Реестр') ? 'page' : undefined"
        @click="openSection(name)"
      >
        <SectionIcon :name="name" />
        {{ name }}
      </button>
    </nav>
    <main class="workspace" id="workspace">
      <div class="heading">
        <div class="heading-copy">
          <button v-if="branchWorksView" type="button" class="quiet-button branch-back" @click="openRegistryCard(selected)">
            <span aria-hidden="true">←</span> К карточке отделения
          </button>
          <small v-if="subtitle" class="heading-context">{{ subtitle }}</small>
          <h1>{{ branchWorksView ? 'Заявки отделения' : section }}</h1>
        </div>
        <label
          v-if="
            branches.length > 1 &&
            !branchWorksView &&
            !['Реестр', analyticsSection, adminSection, worksSection].includes(section)
          "
          class="branch-selector"
        >
          Отделение
          <select v-model="selected">
            <option v-for="b in branches" :key="b.branch_id" :value="b.branch_id">
              {{ b.name }}
            </option>
          </select>
        </label>
      </div>
      <Assistant :key="account.user_id" :scope-id="account.user_id" :branches="branches" :branch="selected" :page-context="assistantContext" :catalog="catalog" :role="account.role" @open="openSection" @work="openWork" @visibility="assistantVisible=$event" />
      <Admin
        v-if="section === adminSection && account.can_administer"
        :branches="branches"
        :catalog="catalog"
        :refresh-directory="refreshDirectory"
        @open-branch="openRegistryCard"
      />
      <div v-else-if="section !== 'Реестр' && !selected" class="panel empty-panel">
        <h2>Нет доступных отделений</h2>
      </div>
      <Analytics
        v-else-if="section === analyticsSection"
        :branches="branches"
        :catalog="catalog"
        :scope-id="account.user_id"
        :role="account.role"
        @context="setAssistantContext"
        @open="(id) => openSection('Учёт', id)"
        @works="(id) => openSection(worksSection, id)"
      />
      <component
        v-else
        :is="sections[section]"
        @context="setAssistantContext"
        :key="section + selected"
        :branches="branches"
        :branch="selected"
        :draft="plannedDraft"
        :navigation-request="operationsRequest"
        :assistant-navigation="meteringRequest"
        @navigation-used="operationsRequest = null"
        :scope-id="account.user_id"
        @draft-used="plannedDraft = null"
        :catalog="catalog"
        :initial-branch="registryBranch"
        :can-administer="account.can_administer"
        :role="account.role"
        :show-work-link="!worksInMenu"
        @open="(id) => openSection('Учёт', id)"
        @open-works="openBranchWorks"
      />
    </main>
  </div>
</template>

<style scoped>
.branch-back { width: fit-content; margin-bottom: 6px; }
@media(min-width:761px){.app-shell.with-assistant{margin-right:410px}}
@media(min-width:761px) and (max-width:1250px){.app-shell.with-assistant{display:block}.with-assistant .section-nav{position:static;display:flex;overflow-x:auto;margin-bottom:20px}.with-assistant .section-nav button{width:auto;white-space:nowrap}}
</style>
