<script setup>
import { ref, computed, defineAsyncComponent, onMounted, onUnmounted, watch } from 'vue'
import Button from 'primevue/button'
import Drawer from 'primevue/drawer'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import Toast from 'primevue/toast'
import { api, authHeaders, roles, setCatalog } from './api'
import Registry from './features/registry/Registry.vue'
import Metering from './features/metering/Metering.vue'
import PhoneCapture from './features/metering/PhoneCapture.vue'
import Analytics from './features/analytics/Analytics.vue'
import Assistant from './features/analytics/AssistantPanel.vue'
import Operations from './features/operations/Operations.vue'
import Admin from './features/admin/Admin.vue'
import SectionIcon from './SectionIcon.vue'
import AppIcon from './components/AppIcon.vue'
import horizontalLogo from './assets/brand/pochta-ru-logo-horizontal.svg'
import stackedLogo from './assets/brand/pochta-ru-logo-stacked.svg'
import energyOffice from './assets/brand/energy-office.webp'

const adminSection = 'Администрирование'
const analyticsSection = 'Аналитика'
const worksSection = 'Эксплуатация'
const networkSection = 'Сеть'
const NetworkDashboard = defineAsyncComponent(() => import('./features/network/NetworkDashboard.vue'))
const phoneCapture = new URLSearchParams(location.search).has('meter-photo')
const phoneTicket = ref(location.hash.slice(1))
const sections = {
  Реестр: Registry,
  Учёт: Metering,
  [worksSection]: Operations,
}
const roleSections = {
  employee: ['Реестр', 'Учёт'],
  branch_manager: [networkSection, 'Реестр', 'Учёт', analyticsSection, worksSection],
  regional_manager: [networkSection, 'Реестр', 'Учёт', analyticsSection, worksSection],
  city_manager: [networkSection, 'Реестр', 'Учёт', analyticsSection, worksSection],
  federal_manager: [networkSection, 'Реестр', 'Учёт', analyticsSection],
  operations: ['Реестр', 'Учёт', worksSection],
  admin: ['Реестр', 'Учёт', worksSection],
}
const networkDemoAccounts = [
  { login: 'network-federal', label: 'Федеральный менеджер' },
  { login: 'network-regional', label: 'Региональный · Свердловская область' },
  { login: 'network-city', label: 'Городской · Екатеринбург' },
  { login: 'network-facility', label: 'Ответственный · сортировочный центр' },
  { login: 'network-employee', label: 'Сотрудник · сортировочный центр Екатеринбург · 01' },
  { login: 'network-operations', label: 'Эксплуатация · Свердловская область' },
]
const otherDemoAccounts = [
  { login: 'manager-23', label: 'Менеджер · Краснодар (23)' },
  { login: 'manager-24', label: 'Менеджер · Красноярск (24)' },
  { login: 'manager-47', label: 'Менеджер · Ленобласть (47)' },
  { login: 'admin', label: 'Администратор' },
]

const account = ref(null),
  branches = ref([]),
  catalog = ref(null),
  selected = ref(''),
  registryBranch = ref(''),
  section = ref('Реестр'),
  mobileNavOpen = ref(false)
const availableSections = computed(() => {
  const visible = roleSections[account.value?.role] ?? ['Реестр']
  return account.value?.can_administer ? [...visible, adminSection] : visible
})
const worksInMenu = computed(() => availableSections.value.includes(worksSection))
const branchWorksView = computed(() => section.value === worksSection && !worksInMenu.value)
const login = ref('network-federal'),
  password = ref(''),
  error = ref(''),
  busy = ref(false)
const plannedDraft = ref(null)
const operationsRequest = ref(null)
const assistantPanel = ref(null)
const assistantVisible = ref(false)
const assistantBusy = ref(false)
const assistantPage = ref({})
const meteringRequest = ref(null)
const analyticsRequest = ref(null)
const registryAnalysisContext = ref({})
watch(section, () => { assistantPage.value = {} }, {flush:'sync'})
const assistantContext = computed(() => ({section:section.value, ...assistantPage.value}))
function setAssistantContext(context) { assistantPage.value = context }

const activeBranch = computed(() =>
  branches.value.find((b) => b.branch_id === selected.value),
)
const branchOptions = computed(() =>
  branches.value.map((b) => ({
    ...b,
    optionLabel: `${b.name} (${b.branch_id})${b.address ? ` · ${b.address}` : ''}`,
  })),
)

function openWork(request) {
  openSection(worksSection, request.branch_id)
  operationsRequest.value = request
}
function preparePlan(draft) {
  plannedDraft.value = draft
  openSection(worksSection, draft.branch_id)
}

const subtitle = computed(() => {
  if (section.value === networkSection) return ''
  if (section.value === adminSection) return 'Справочники, доступ и настройки'
  if (!branches.value.length) return 'Нет доступных отделений'
  if (section.value === analyticsSection) return 'Сравнение доступных отделений и ресурсов'
  if (section.value === worksSection && !branchWorksView.value) return 'Работы и сроки по доступным отделениям'
  if (section.value !== 'Реестр') {
    const active = activeBranch.value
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
  section.value = availableSections.value[0] || 'Реестр'
  try {
    const saved = JSON.parse(sessionStorage.getItem('energy.navigation.' + actor.user_id) || 'null')
    if (saved && availableSections.value.includes(saved.section)) section.value = saved.section
    if (saved && list.some((b) => b.branch_id === saved.branch)) selected.value = saved.branch
  } catch { /* A stale navigation preference must not prevent login. */ }
}
watch([section, selected], () => {
  if (account.value) {
    sessionStorage.setItem(
      'energy.navigation.' + account.value.user_id,
      JSON.stringify({ section: section.value, branch: selected.value }),
    )
  }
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
  registryAnalysisContext.value = { ...assistantPage.value }
  if (id) selected.value = id
  registryBranch.value = id
  section.value = 'Реестр'
  mobileNavOpen.value = false
}
function openSection(name, branchId, sourceContext) {
  if (!availableSections.value.includes(name)) return
  if (name === 'Реестр' && !branchId) registryBranch.value = ''
  if (branchId) selected.value = branchId
  if (name === 'Учёт') meteringRequest.value = sourceContext ? { ...sourceContext } : null
  if (name === analyticsSection) {
    const context = sourceContext || assistantPage.value
    analyticsRequest.value = branchId ? {
      branch_id: branchId,
      resource_id: context.resource_id || registryAnalysisContext.value.resource_id || 'EL',
      period: context.period || registryAnalysisContext.value.period || '2026-10',
    } : null
  }
  if (name === worksSection && branchId) operationsRequest.value = { branch_id: branchId }
  section.value = name
  mobileNavOpen.value = false
}
function openBranchWorks(id) {
  selected.value = id
  operationsRequest.value = { branch_id: id }
  section.value = worksSection
  mobileNavOpen.value = false
}
function openNetworkMetering(id, resource, period) {
  openSection('Учёт', id, { branch_id: id, resource_id: resource, period })
}
watch(section, (next, prev) => {
  if (prev === 'Реестр' && next !== 'Реестр') {
    registryBranch.value = ''
  }
})
async function quickLogin(demoLogin) {
  if (busy.value) return
  login.value = demoLogin
  if (!password.value) password.value = 'PostCode-demo1!'
  await enter()
}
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
  analyticsRequest.value = null
  registryAnalysisContext.value = {}
  // Capture authorization before clearing the browser session. A failed network
  // cleanup must not prevent a local logout.
  if (sessionStorage.getItem('energy.token')) {
    fetch('/api/v1/assistant/conversations', {
      method: 'DELETE',
      headers: authHeaders(),
      keepalive: true,
    }).catch(() => {})
  }
  if (account.value) sessionStorage.removeItem('energy.assistant.' + account.value.user_id)
  assistantVisible.value = false
  if (account.value) sessionStorage.removeItem('energy.navigation.' + account.value.user_id)
  plannedDraft.value = null
  mobileNavOpen.value = false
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
/** Blocks wheel scroll-chaining to the background page whenever a modal overlay is open. */
function guardModalWheel(event) {
  if (!document.querySelector('.p-overlay-mask')) return
  let node = event.target instanceof Element ? event.target : null
  while (node && node !== document.body) {
    if (node.classList?.contains('p-overlay-mask')) break
    const style = getComputedStyle(node)
    const canScrollY =
      (style.overflowY === 'auto' || style.overflowY === 'scroll') &&
      node.scrollHeight > node.clientHeight
    if (canScrollY) {
      const atTop = node.scrollTop <= 0 && event.deltaY < 0
      const atBottom =
        node.scrollTop + node.clientHeight >= node.scrollHeight - 1 &&
        event.deltaY > 0
      if (!atTop && !atBottom) return
    }
    node = node.parentElement
  }
  event.preventDefault()
}
onMounted(async () => {
  window.addEventListener('wheel', guardModalWheel, { passive: false })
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
  window.removeEventListener('wheel', guardModalWheel)
  window.removeEventListener('hashchange', updatePhoneTicket)
  window.removeEventListener('session-expired', expired)
})
</script>
<template>
  <Toast position="bottom-right" />
  <header class="app-header">
    <div class="app-bar">
      <div class="brand">
        <button
          v-if="account && !phoneCapture"
          type="button"
          class="mobile-menu-trigger"
          aria-label="Открыть разделы"
          @click="mobileNavOpen = true"
        >
          <AppIcon name="menu" :size="20" />
        </button>
        <picture>
          <source media="(max-width: 560px)" :srcset="stackedLogo" />
          <img :src="horizontalLogo" alt="Почта России" width="269" height="39" />
        </picture>
        <span class="brand-name">Энергоучёт</span>
      </div>
      <div v-if="account" class="identity">
        <button
          type="button"
          class="quiet-button assistant-launch"
          :class="{ 'is-active': assistantVisible }"
          :aria-expanded="assistantVisible"
          @click="assistantPanel?.toggle()"
        >
          <AppIcon name="chat" :size="15" />
          <span>{{ assistantBusy ? 'Помощник…' : 'Помощник' }}</span>
        </button>
        <span class="identity-badge">{{ roles[account.role] }}</span>
        <button type="button" class="quiet-button" @click="logout">Выйти</button>
      </div>
    </div>
  </header>

  <PhoneCapture v-if="phoneCapture" :key="phoneTicket" :ticket="phoneTicket" />

  <main v-else-if="!account" class="login">
    <section class="intro" aria-labelledby="intro-heading">
      <h1 id="intro-heading">Энергоучёт сети Почты России</h1>
      <p>Показания счётчиков, анализ расхода и работы по обслуживанию в одном рабочем пространстве.</p>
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
      <div class="login-demo">
        <div class="login-demo-title">Сетевой обзор (281 объект)</div>
        <div class="demo-roles" role="group" aria-label="Сетевые демо-роли">
          <button
            v-for="demo in networkDemoAccounts"
            :key="demo.login"
            type="button"
            class="demo-role-chip"
            :class="{ active: login === demo.login }"
            :disabled="busy"
            @click="quickLogin(demo.login)"
          >
            {{ demo.label }}
          </button>
        </div>
        <div class="login-demo-title login-demo-subtitle">Регионы и администрирование</div>
        <div class="demo-roles" role="group" aria-label="Региональные и системные роли">
          <button
            v-for="demo in otherDemoAccounts"
            :key="demo.login"
            type="button"
            class="demo-role-chip"
            :class="{ active: login === demo.login }"
            :disabled="busy"
            @click="quickLogin(demo.login)"
          >
            {{ demo.label }}
          </button>
        </div>
        <p>Локальный пароль по умолчанию: <code>PostCode-demo1!</code></p>
      </div>
    </form>
  </main>

  <div v-else class="app-shell" :class="{ 'with-assistant': assistantVisible }">
    <Drawer v-model:visible="mobileNavOpen" header="Разделы" position="left" :style="{ width: '280px', maxWidth: '86vw' }">
      <div class="mobile-drawer-role">{{ roles[account.role] }}</div>
      <nav class="mobile-drawer-nav" aria-label="Мобильная навигация">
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
    </Drawer>

    <nav class="section-nav" aria-label="Разделы">
      <span class="section-nav-label">Кабинет</span>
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
          <button
            v-if="branchWorksView"
            type="button"
            class="quiet-button branch-back"
            @click="openRegistryCard(selected)"
          >
            <AppIcon name="arrowLeft" :size="15" />
            К карточке отделения
          </button>
          <small v-if="subtitle" class="heading-context">{{ subtitle }}</small>
          <h1>{{ branchWorksView ? 'Заявки отделения' : section }}</h1>
        </div>
        <div
          v-if="!branchWorksView && !['Реестр', analyticsSection, adminSection, worksSection, networkSection].includes(section)"
          class="heading-controls"
        >
          <label v-if="branches.length > 1" class="branch-selector">
            Отделение
            <Select
              v-model="selected"
              :options="branchOptions"
              optionLabel="optionLabel"
              optionValue="branch_id"
              filter
              filterPlaceholder="Поиск по названию или коду"
              emptyFilterMessage="Отделения не найдены"
              placeholder="Выберите отделение"
            />
          </label>
          <div v-if="selected" class="heading-jumps">
            <button type="button" class="quiet-button" @click="openRegistryCard(selected)">
              <AppIcon name="building" :size="15" />
              Карточка ОПС
            </button>
            <button
              v-if="worksInMenu"
              type="button"
              class="quiet-button"
              @click="openSection(worksSection, selected)"
            >
              <AppIcon name="clipboard" :size="15" />
              Заявки ОПС
            </button>
            <button
              v-if="availableSections.includes(analyticsSection)"
              type="button"
              class="quiet-button"
              @click="openSection(analyticsSection)"
            >
              <AppIcon name="chart" :size="15" />
              Аналитика
            </button>
          </div>
        </div>
      </div>

      <Assistant
        ref="assistantPanel"
        :key="account.user_id"
        :scope-id="account.user_id"
        :branches="branches"
        :branch="selected"
        :page-context="assistantContext"
        :catalog="catalog"
        :role="account.role"
        @open="openSection"
        @work="openWork"
        @visibility="assistantVisible = $event"
        @busy="assistantBusy = $event"
      />

      <KeepAlive>
        <NetworkDashboard
          v-if="section === networkSection"
          :key="account.user_id"
          :account="account"
          :branch="activeBranch"
          :catalog="catalog"
          @context="setAssistantContext"
          @open-branch="openRegistryCard"
          @metering="openNetworkMetering"
          @works="openBranchWorks"
        />
      </KeepAlive>

      <Admin
        v-if="section === adminSection && account.can_administer"
        :branches="branches"
        :catalog="catalog"
        :refresh-directory="refreshDirectory"
        @open-branch="openRegistryCard"
      />
      <div v-else-if="section !== networkSection && section !== 'Реестр' && !selected" class="panel empty-panel">
        <h2>Нет доступных отделений</h2>
        <p>Обратитесь к администратору для назначения доступа к отделениям.</p>
      </div>
      <Analytics
        v-else-if="section === analyticsSection"
        :key="JSON.stringify(analyticsRequest)"
        :initial-context="analyticsRequest"
        :branches="branches"
        :catalog="catalog"
        :scope-id="account.user_id"
        :role="account.role"
        @context="setAssistantContext"
        @open="(id) => openSection('Учёт', id)"
        @works="(id) => openSection(worksSection, id)"
      />
      <component
        v-else-if="section !== networkSection"
        :is="sections[section]"
        @context="setAssistantContext"
        :key="section === 'Учёт' ? section + selected : section"
        :branches="branches"
        :branch="selected"
        :draft="plannedDraft"
        :navigation-request="operationsRequest"
        :assistant-navigation="meteringRequest"
        @navigation-used="operationsRequest = null"
        :scope-id="account.user_id"
        @draft-used="plannedDraft = null"
        :catalog="catalog"
        :initial-branch="registryBranch || selected"
        :mobile-direct="Boolean(registryBranch)"
        :can-administer="account.can_administer"
        :role="account.role"
        :show-work-link="!worksInMenu"
        :show-analytics-link="availableSections.includes(analyticsSection)"
        @open="(id) => openSection('Учёт', id)"
        @open-works="openBranchWorks"
        @analytics="(id) => openSection(analyticsSection, id)"
        @select-branch="(id) => { if (id) selected = id }"
      />
    </main>
  </div>
</template>

<style scoped>
.branch-back { width: fit-content; margin-bottom: 8px; }
.assistant-launch {
  border: 1px solid var(--stroke);
  background: var(--blue-soft);
  color: var(--accent);
}
.assistant-launch:hover,
.assistant-launch.is-active {
  background: var(--blue-selected);
  border-color: #9bb1ff;
  color: var(--accent);
}
@media (min-width: 881px) {
  .app-shell.with-assistant {
    margin-right: 410px;
  }
}
@media (min-width: 881px) and (max-width: 1550px) {
  .app-shell.with-assistant {
    display: block;
  }
  .with-assistant .section-nav {
    position: static;
    display: flex;
    flex-wrap: nowrap;
    gap: 6px;
    width: fit-content;
    max-width: 100%;
    padding: 8px;
    overflow-x: auto;
    margin-bottom: 18px;
  }
  .with-assistant .section-nav-label {
    display: none;
  }
  .with-assistant .section-nav button {
    width: auto;
    min-height: 38px;
    padding: 7px 12px;
    white-space: nowrap;
  }
}
@media (max-width: 560px) {
  .assistant-launch {
    gap: 5px;
    padding-inline: 9px;
  }
}
</style>
