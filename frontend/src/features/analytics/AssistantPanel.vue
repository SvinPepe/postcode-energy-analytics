<script setup>
import { ref, computed, watch, onMounted, onUnmounted, nextTick } from 'vue'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import Textarea from 'primevue/textarea'
import { api, authHeaders } from '../../api'
import AppIcon from '../../components/AppIcon.vue'
import AssistantSources from './AssistantSources.vue'
import { renderAnswer } from './assistantMarkdown.js'
const props = defineProps([
  'branches',
  'branch',
  'catalog',
  'role',
  'scopeId',
  'pageContext',
])
const emit = defineEmits(['open', 'work', 'visibility', 'busy'])
const visible = ref(false),
  historyOpen = ref(false),
  models = ref([]),
  model = ref('local')
const chats = ref([]),
  chatID = ref(''),
  chatTitle = ref('Новый чат'),
  messages = ref([])
const question = ref(''),
  busy = ref(false),
  loading = ref(false),
  error = ref(''),
  progress = ref(''),
  log = ref(null)
const follow = ref(true),
  rename = ref(false),
  titleDraft = ref(''),
  deleting = ref(false)
let controller,
  restored = false
const storageKey = 'energy.assistant.' + props.scopeId
const permission = computed(() =>
  JSON.stringify([props.role, props.branches.map((b) => b.branch_id).sort()]),
)
const context = computed(() => ({
  section: props.pageContext?.section || '',
  branch_id: props.pageContext?.branch_id || '',
  resource_id: props.pageContext?.resource_id || '',
  period: props.pageContext?.period || '',
  region_id: props.pageContext?.region_id || '',
  city_id: props.pageContext?.city_id || '',
  kind: props.pageContext?.kind || '',
}))
const contextLabel = computed(() => {
  const c = context.value
  const b =
    props.branches.find((b) => b.branch_id === c.branch_id)?.name ||
    props.pageContext?.scope_label ||
    (c.region_id ? props.catalog?.regions?.find(r => r.id === c.region_id)?.name : '') ||
    'Все доступные объекты'
  const r =
    props.catalog?.resources?.find((r) => r.resource_id === c.resource_id)
      ?.name || 'Все ресурсы'
  return [c.section, b, r, c.period].filter(Boolean).join(', ')
})
const remote = computed(
  () => models.value.find((m) => m.id === model.value)?.remote,
)
function persist() {
  if (!restored || !sessionStorage.getItem('energy.token')) return
  try {
    sessionStorage.setItem(
      storageKey,
      JSON.stringify({
        permission: permission.value,
        visible: visible.value,
        chat: chatID.value,
        model: model.value,
      }),
    )
  } catch {
    /* Server owns chat history. */
  }
}
watch(visible, (v) => {
  emit('visibility', v)
  persist()
  if (v) scroll()
})
watch(busy, (v) => emit('busy', v))
watch(model, persist)
watch(permission, async () => {
  controller?.abort()
  chatID.value = ''
  chatTitle.value = 'Новый чат'
  historyOpen.value = false
  rename.value = false
  deleting.value = false
  messages.value = []
  chats.value = []
  persist()
  try {
    await refreshChats()
  } catch (e) {
    error.value = e.message
  }
})
async function refreshModels() {
  models.value = await api('/assistant/models')
  if (!models.value.some((m) => m.id === model.value))
    model.value = models.value.find((m) => m.default)?.id || 'local'
}
async function settingsChanged() {
  try {
    await refreshModels()
  } catch (e) {
    error.value = e.message
  }
}
async function refreshChats() {
  chats.value = await api('/assistant/chats')
}
async function selectChat(id) {
  if (busy.value || loading.value) return
  loading.value = true
  error.value = ''
  try {
    const chat = await api('/assistant/chats/' + encodeURIComponent(id))
    chatID.value = chat.id
    chatTitle.value = chat.title
    messages.value = (chat.turns || []).flatMap((t) => [
      { question: t.question },
      { reply: t.reply },
    ])
    historyOpen.value = false
    rename.value = false
    deleting.value = false
    follow.value = true
    persist()
    scroll()
  } catch (e) {
    error.value = e.message
  } finally {
    loading.value = false
  }
}
function newChat() {
  if (busy.value) return
  chatID.value = ''
  chatTitle.value = 'Новый чат'
  messages.value = []
  error.value = ''
  historyOpen.value = false
  rename.value = false
  deleting.value = false
  persist()
}
function startRename() { rename.value = !rename.value; titleDraft.value = chatTitle.value; deleting.value = false }
function startDelete() { deleting.value = !deleting.value; rename.value = false }
async function renameChat() {
  const title = titleDraft.value.trim()
  if (!title || !chatID.value || busy.value || loading.value) return
  loading.value = true
  error.value = ''
  try {
    const chat = await api(
      '/assistant/chats/' + encodeURIComponent(chatID.value),
      { method: 'PATCH', body: { title } },
    )
    chatTitle.value = chat.title
    rename.value = false
    await refreshChats()
  } catch (e) {
    error.value = e.message
  } finally {
    loading.value = false
  }
}
async function deleteChat() {
  if (!chatID.value || busy.value || loading.value) return
  loading.value = true
  error.value = ''
  try {
    await api('/assistant/chats/' + encodeURIComponent(chatID.value), {
      method: 'DELETE',
    })
    newChat()
    await refreshChats()
  } catch (e) {
    error.value = e.message
  } finally {
    loading.value = false
  }
}
function trackScroll() {
  const el = log.value
  if (el) follow.value = el.scrollHeight - el.scrollTop - el.clientHeight < 64
}
async function scroll(force = false) {
  if (force) follow.value = true
  await nextTick()
  if (follow.value && log.value) log.value.scrollTop = log.value.scrollHeight
}
onMounted(async () => {
  try {
    await refreshModels()
    model.value = models.value.find((m) => m.default)?.id || 'local'
    const saved = JSON.parse(sessionStorage.getItem(storageKey) || 'null')
    if (saved?.permission === permission.value) {
      visible.value = !!saved.visible
      if (models.value.some((m) => m.id === saved.model))
        model.value = saved.model
    }
    await refreshChats()
    if (
      saved?.permission === permission.value &&
      chats.value.some((c) => c.id === saved.chat)
    )
      await selectChat(saved.chat)
  } catch (e) {
    error.value = e.message
  }
  restored = true
  emit('visibility', visible.value)
  persist()
  window.addEventListener('energy:assistant-settings-changed', settingsChanged)
})
onUnmounted(() => {
  persist()
  controller?.abort()
  emit('busy', false)
  emit('visibility', false)
  window.removeEventListener(
    'energy:assistant-settings-changed',
    settingsChanged,
  )
})
defineExpose({
  toggle() {
    visible.value = !visible.value
  },
})
async function ask() {
  const text = question.value.trim()
  if (!text || busy.value || loading.value) return
  // Snapshot the page: navigation during generation does not alter the request.
  const page = { ...context.value }
  busy.value = true
  error.value = ''
  progress.value = 'Подключаюсь…'
  controller = new AbortController()
  let target,
    completed = false
  try {
    if (!chatID.value) {
      const chat = await api('/assistant/chats', { method: 'POST' })
      chatID.value = chat.id
      chatTitle.value = chat.title
      persist()
    }
    question.value = ''
    messages.value.push(
      { question: text },
      { pending: true, reply: { answer: '', sources: [], notice: '' } },
    )
    target = messages.value[messages.value.length - 1]
    scroll(true)
    const receive = (event) => {
      if (event.type === 'status') progress.value = event.text
      if (event.type === 'answer_start') target.reply.answer = ''
      if (event.type === 'delta') {
        target.reply.answer += event.text
        scroll()
      }
      if (event.type === 'source') target.reply.sources.push(event.data)
      if (event.type === 'error') throw new Error(event.text)
      if (event.type === 'done') {
        target.reply = event.data
        target.pending = false
        completed = true
        scroll()
      }
    }
    const res = await fetch(
      '/api/v1/assistant/chats/' +
        encodeURIComponent(chatID.value) +
        '/messages?stream=1',
      {
        method: 'POST',
        headers: {
          ...authHeaders(),
          'Content-Type': 'application/json',
          Accept: 'text/event-stream',
        },
        body: JSON.stringify({
          question: text,
          model: model.value,
          context: page,
        }),
        signal: controller.signal,
      },
    )
    if (!res.ok) {
      const data = await res.json().catch(() => null)
      if (res.status === 401) window.dispatchEvent(new Event('session-expired'))
      throw new Error(data?.message || 'Ошибка запроса (' + res.status + ')')
    }
    const reader = res.body.getReader(),
      decoder = new TextDecoder()
    let buffer = ''
    for (;;) {
      const { value, done } = await reader.read()
      buffer += decoder
        .decode(value || new Uint8Array(), { stream: !done })
        .replace(/\r\n/g, '\n')
      let end
      while ((end = buffer.indexOf('\n\n')) >= 0) {
        const frame = buffer.slice(0, end)
        buffer = buffer.slice(end + 2)
        for (const line of frame.split('\n'))
          if (line.startsWith('data: ')) receive(JSON.parse(line.slice(6)))
      }
      if (done) break
    }
    if (!completed) throw new Error('Соединение прервано. Повторите вопрос.')
    await refreshChats()
    chatTitle.value =
      chats.value.find((c) => c.id === chatID.value)?.title || chatTitle.value
  } catch (e) {
    error.value =
      e.name === 'AbortError'
        ? 'Ответ остановлен. Можно повторить вопрос.'
        : e.message
    if (target && !completed) {
      target.pending = false
      target.reply.notice =
        'Незавершённый ответ. Предложения действий проверяйте в журнале перед подтверждением.'
    }
  } finally {
    controller = null
    busy.value = false
    progress.value = ''
    persist()
    scroll()
  }
}
function open(section, branch, sourceContext) {
  emit('open', section, branch || context.value.branch_id || props.branch, sourceContext)
}
</script>
<template>
  <aside
    v-show="visible"
    class="assistant-panel"
    aria-label="Помощник"
    :aria-busy="busy"
  >
    <header class="assistant-head">
      <button
        type="button"
        class="quiet-button"
        @click="historyOpen = !historyOpen"
        :aria-expanded="historyOpen"
        :aria-label="historyOpen ? 'Вернуться к переписке' : 'Список чатов'"
      >
        <AppIcon :name="historyOpen ? 'arrowLeft' : 'list'" :size="15" />
        <span>{{ historyOpen ? 'Назад' : 'Чаты' }}</span>
      </button>
      <h2 :title="chatTitle">{{ chatTitle }}</h2>
      <button
        type="button"
        class="quiet-button head-close"
        @click="visible = false"
        aria-label="Свернуть помощника"
        title="Свернуть"
      >
        <AppIcon name="close" :size="15" />
        <span class="close-label">Свернуть</span>
      </button>
    </header>
    <section
      v-if="historyOpen"
      class="assistant-history"
      aria-label="Ваши чаты"
    >
      <div class="history-heading">
        <h3>Ваши чаты</h3>
        <Button
          type="button"
          label="Новый чат"
          size="small"
          :disabled="busy || loading"
          @click="newChat"
        />
      </div>
      <div v-if="!chats.length" class="assistant-empty">
        <p class="muted">
          Здесь появятся ваши диалоги. Срок хранения задаёт администратор.
        </p>
      </div>
      <button
        v-for="chat in chats"
        :key="chat.id"
        type="button"
        class="chat-row quiet-button"
        :class="{ 'chat-active': chat.id === chatID }"
        :disabled="busy || loading"
        :aria-current="chat.id === chatID ? 'true' : undefined"
        @click="selectChat(chat.id)"
      >
        <span class="chat-row-title">{{ chat.title }}</span>
        <small>{{ new Date(chat.updated_at).toLocaleDateString('ru-RU') }}</small>
      </button>
      <template v-if="chatID">
        <div class="chat-management">
          <button
            type="button"
            class="quiet-button"
            :disabled="busy || loading"
            @click="startRename"
          >
            Переименовать
          </button>
          <button
            type="button"
            class="quiet-button"
            :disabled="busy || loading"
            @click="startDelete"
          >
            Удалить чат
          </button>
        </div>
        <form v-if="rename" class="rename-form" @submit.prevent="renameChat">
          <label>
            Название
            <InputText v-model="titleDraft" maxlength="80" required />
          </label>
          <div class="inline-actions">
            <Button
              type="submit"
              label="Сохранить"
              size="small"
              :loading="loading"
              :disabled="busy || loading || !titleDraft.trim()"
            />
            <button
              type="button"
              class="quiet-button"
              :disabled="loading"
              @click="rename = false"
            >
              Отмена
            </button>
          </div>
        </form>
        <div v-if="deleting" class="notice delete-confirm">
          <p>Удалить этот чат и его переписку?</p>
          <div class="inline-actions">
            <Button
              type="button"
              label="Удалить"
              severity="danger"
              size="small"
              :loading="loading"
              :disabled="busy || loading"
              @click="deleteChat"
            />
            <button
              type="button"
              class="quiet-button"
              :disabled="loading"
              @click="deleting = false"
            >
              Отмена
            </button>
          </div>
        </div>
      </template>
      <p v-if="error" role="alert" class="notice notice-error">{{ error }}</p>
    </section>
    <template v-else>
      <p class="page-context" :title="contextLabel">
        <strong>На странице:</strong> {{ contextLabel }}
      </p>
      <div
        ref="log"
        class="assistant-log"
        role="log"
        aria-label="Переписка"
        aria-live="off"
        @scroll.passive="trackScroll"
      >
        <div v-if="!messages.length" class="assistant-empty">
          <h3>Чем помочь?</h3>
          <p>
            Можно проверить расходы, разобраться в отклонениях или подготовить
            работу. Помощник видит контекст открытой страницы. Вопрос можно
            задать и о других доступных отделениях или ресурсах.
          </p>
          <p class="muted">Изменения вы проверите перед применением.</p>
        </div>
        <article
          v-for="(m, i) in messages"
          :key="chatID + ':' + i"
          :class="[
            'assistant-message',
            m.question ? 'user-message' : 'answer-message',
          ]"
        >
          <template v-if="m.question">
            <strong>Вы</strong>
            <p>{{ m.question }}</p>
          </template>
          <template v-else>
            <strong>Помощник</strong>
            <div
              class="assistant-answer"
              v-html="
                renderAnswer(
                  m.reply.answer || (m.pending ? progress : 'Ответ не получен'),
                  branches,
                )
              "
            />
            <small v-if="m.pending" class="pending-note">
              Ответ формируется, проверка ещё не завершена.
            </small>
            <p v-if="m.reply.notice" class="assistant-notice">
              {{ m.reply.notice }}
            </p>
            <AssistantSources
              :sources="m.reply.sources || []"
              :branches="branches"
              :branch="context.branch_id || props.branch"
              :catalog="catalog"
              :pending="m.pending"
              @work="emit('work', $event)"
              @open="open"
            />
          </template>
        </article>
      </div>
      <button
        v-if="!follow"
        type="button"
        class="quiet-button assistant-jump"
        @click="scroll(true)"
      >
        К новым сообщениям ↓
      </button>
      <form class="assistant-compose" @submit.prevent="ask">
        <p v-if="error" role="alert" class="notice notice-error">{{ error }}</p>
        <p v-if="busy" role="status" class="assistant-progress">{{ progress }}</p>
        <label class="question-label">
          Ваш вопрос
          <Textarea
            v-model="question"
            rows="2"
            autoResize
            maxlength="1200"
            placeholder="Спросите или поручите задачу"
            :disabled="busy || loading"
            @keydown.ctrl.enter.prevent="ask"
          />
        </label>
        <div class="compose-actions">
          <div class="model-choice">
            <Select
              v-model="model"
              :options="models"
              optionLabel="name"
              optionValue="id"
              appendTo="self"
              :disabled="busy || loading"
              aria-label="Модель помощника"
              class="model-select"
            />
          </div>
          <button
            v-if="busy"
            type="button"
            class="quiet-button"
            @click="controller?.abort()"
          >
            Остановить
          </button>
          <Button
            v-else
            type="submit"
            label="Отправить"
            :disabled="loading || !question.trim()"
          />
        </div>
        <div class="compose-foot">
          <small class="model-notice">{{
            remote
              ? 'Вопрос и нужные данные передаются провайдеру. Не вводите секреты.'
              : 'Режим данных без языковой модели. Для диалога нужна подключённая модель.'
          }}</small>
          <small v-if="!busy" class="shortcut-hint">Ctrl+Enter</small>
        </div>
      </form>
    </template>
  </aside>
</template>
<style scoped>
.assistant-panel {
  position: fixed;
  right: 0;
  top: 67px;
  bottom: 0;
  width: 410px;
  max-width: 100vw;
  z-index: 40;
  background: var(--surface, #fff);
  border-left: 1px solid var(--stroke);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-md);
}
.assistant-head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  border-bottom: 1px solid var(--stroke);
  background: var(--surface);
  min-height: 58px;
}
.assistant-head h2 {
  flex: 1;
  min-width: 0;
  margin: 0;
  font-size: 15.5px;
  font-weight: 650;
  letter-spacing: -.01em;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.head-close {
  flex-shrink: 0;
}
.page-context {
  margin: 0;
  padding: 8px 16px;
  font-size: 12px;
  color: var(--muted);
  background: var(--surface-soft);
  line-height: 1.45;
  border-bottom: 1px solid var(--stroke);
  max-height: 68px;
  overflow: auto;
  flex-shrink: 0;
}
.page-context strong {
  color: var(--ink);
  font-weight: 600;
}
.assistant-history {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 16px;
}
.history-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 14px;
}
.history-heading h3 {
  margin: 0;
  font-size: 16px;
  font-weight: 650;
}
.chat-row {
  display: flex;
  width: 100%;
  text-align: left;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin: 6px 0;
  padding: 11px 12px;
  min-height: 44px;
  background: var(--surface-soft);
  border: 1px solid var(--stroke);
  font-weight: 500;
}
.chat-row-title {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.chat-row small {
  white-space: nowrap;
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  color: var(--muted);
  flex-shrink: 0;
}
.chat-active {
  background: var(--blue-selected);
  border-color: #9bb1ff;
  color: var(--accent);
  font-weight: 600;
}
.chat-management {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 18px;
  padding-top: 14px;
  border-top: 1px solid var(--stroke);
}
.rename-form {
  margin-top: 12px;
  padding: 12px;
  border: 1px solid var(--stroke);
  border-radius: 12px;
  background: var(--surface-soft);
}
.rename-form .p-inputtext {
  width: 100%;
}
.delete-confirm {
  margin-top: 12px;
}
.delete-confirm p {
  margin: 0 0 10px;
  font-weight: 500;
}
.inline-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: 8px;
}
.muted {
  color: var(--muted);
  line-height: 1.55;
}
.assistant-log {
  flex: 1;
  overflow: auto;
  min-height: 80px;
  padding: 16px;
  overscroll-behavior: contain;
  overflow-anchor: none;
}
.assistant-message {
  overflow-wrap: anywhere;
  margin-bottom: 18px;
}
.assistant-message > strong {
  display: block;
  margin-bottom: 4px;
  font-size: 12px;
  font-weight: 650;
  color: var(--muted);
}
.assistant-message p {
  margin: 6px 0;
}
.user-message {
  background: var(--blue-soft);
  border: 1px solid var(--stroke);
  padding: 11px 14px;
  border-radius: 14px;
}
.user-message > strong {
  color: var(--accent);
}
.user-message p {
  white-space: pre-wrap;
  margin-bottom: 0;
}
.answer-message {
  padding-bottom: 14px;
  border-bottom: 1px solid var(--stroke);
}
.answer-message:last-child {
  border-bottom: 0;
  padding-bottom: 0;
}
.assistant-answer {
  line-height: 1.62;
  font-size: 14px;
}
.assistant-answer :deep(p) {
  margin: 8px 0;
}
.assistant-answer :deep(p:first-child) {
  margin-top: 0;
}
.assistant-answer :deep(h1),
.assistant-answer :deep(h2),
.assistant-answer :deep(h3) {
  font-size: 15px;
  font-weight: 650;
  line-height: 1.35;
  margin: 16px 0 8px;
}
.assistant-answer :deep(ul),
.assistant-answer :deep(ol) {
  padding-left: 20px;
  margin: 8px 0;
}
.assistant-answer :deep(li) {
  margin: 5px 0;
}
.assistant-answer :deep(pre) {
  overflow: auto;
  padding: 10px 12px;
  background: var(--surface-soft);
  border: 1px solid var(--stroke);
  border-radius: 10px;
  font-size: 12.5px;
}
.assistant-answer :deep(code) {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  font-size: 0.92em;
}
.assistant-answer :deep(table) {
  display: block;
  overflow: auto;
  border-collapse: collapse;
  max-width: 100%;
  margin: 10px 0;
  font-size: 12.5px;
  font-variant-numeric: tabular-nums;
}
.assistant-answer :deep(th) {
  background: var(--surface-soft);
  color: var(--ink);
  font-weight: 650;
}
.assistant-answer :deep(th),
.assistant-answer :deep(td) {
  padding: 7px 9px;
  border: 1px solid var(--stroke);
  vertical-align: top;
  text-align: left;
}
.assistant-answer :deep(blockquote) {
  margin: 10px 0;
  padding: 8px 12px;
  border-left: 3px solid var(--accent);
  border-radius: 0 8px 8px 0;
  background: var(--surface-soft);
  color: var(--muted);
}
.assistant-empty {
  padding: 16px;
  border: 1px solid var(--stroke);
  border-radius: 14px;
  background: var(--surface-soft);
}
.assistant-empty h3 {
  font-weight: 650;
  margin-bottom: 8px;
}
.assistant-empty p {
  line-height: 1.58;
  margin-bottom: 8px;
}
.assistant-empty p:last-child {
  margin-bottom: 0;
}
.pending-note {
  margin-top: 6px;
  font-size: 12px;
}
.assistant-notice,
.model-notice {
  font-size: 11.5px;
  line-height: 1.45;
  color: var(--muted);
}
.assistant-notice {
  margin-top: 8px;
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--warning-bg);
  color: var(--warning-ink);
}
.assistant-progress {
  margin: 0 0 8px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--accent);
}
.assistant-jump {
  align-self: center;
  margin: 4px 8px 8px;
  flex-shrink: 0;
  border: 1px solid var(--stroke);
  background: var(--surface);
  box-shadow: var(--shadow-sm);
}
.assistant-compose {
  padding: 12px 16px 14px;
  border-top: 1px solid var(--stroke);
  background: var(--surface);
  flex-shrink: 0;
}
.question-label {
  display: grid;
  gap: 6px;
  margin: 0;
  font-size: 12.5px;
}
.assistant-compose :deep(.p-textarea) {
  width: 100%;
  min-height: 60px;
  max-height: 140px;
  overflow-y: auto !important;
  resize: none;
}
.compose-actions {
  display: flex;
  gap: 8px;
  align-items: center;
  margin: 10px 0 8px;
}
.compose-actions > :deep(.p-button),
.compose-actions > button {
  flex-shrink: 0;
}
.model-choice {
  flex: 1;
  min-width: 0;
}
.model-select {
  width: 100%;
  font-size: 13px;
}
.compose-foot {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}
.model-notice {
  display: block;
}
.shortcut-hint {
  flex-shrink: 0;
  font-size: 11px;
  white-space: nowrap;
}
@media (max-width: 880px) {
  .assistant-panel {
    top: 0;
    width: 100%;
    z-index: 60;
    height: 100dvh;
    bottom: auto;
    border-left: 0;
  }
  .assistant-head {
    padding: 8px 12px;
  }
  .assistant-compose {
    padding-bottom: max(14px, env(safe-area-inset-bottom));
  }
  .shortcut-hint {
    display: none;
  }
}
@media (max-width: 420px) {
  .close-label {
    display: none;
  }
}
</style>
