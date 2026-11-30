<script setup>
import { ref, computed, watch, onMounted, onUnmounted, nextTick } from 'vue'
import { api, authHeaders, branchPath } from '../../api'
import AssistantSources from './AssistantSources.vue'
const props = defineProps(['branches', 'branch', 'catalog', 'role', 'scopeId'])
const emit = defineEmits(['open', 'work', 'visibility'])
const visible = ref(false),
  settings = ref(false),
  branch = ref(props.branch),
  resource = ref('water'),
  period = ref('2026-10'),
  model = ref('local')
const models = ref([]),
  conversation = ref(''),
  messages = ref([]),
  question = ref(''),
  busy = ref(false),
  error = ref(''),
  progress = ref(''),
  log = ref(null)
let controller,
  restoring = true
const threads = {}
const permission = computed(() =>
  JSON.stringify([props.role, props.branches.map((b) => b.branch_id).sort()]),
)
const storageKey = computed(() => 'energy.assistant.' + props.scopeId)
const contextKey = () =>
  JSON.stringify([branch.value, resource.value, period.value, model.value])
const activeName = computed(
  () =>
    props.branches.find((b) => b.branch_id === branch.value)?.name ||
    'Выберите отделение',
)
const remote = computed(
  () => models.value.find((m) => m.id === model.value)?.remote,
)
function persist() {
  delete threads[contextKey()]
  threads[contextKey()] = {
    conversation: conversation.value,
    messages: messages.value.filter((m) => !m.pending).slice(-60),
  }
  const entries = Object.entries(threads).slice(-16)
  try {
    sessionStorage.setItem(
      storageKey.value,
      JSON.stringify({
        permission: permission.value,
        visible: visible.value,
        context: [branch.value, resource.value, period.value, model.value],
        threads: Object.fromEntries(entries),
      }),
    )
  } catch {
    /* The server still retains bounded history if browser storage is full. */
  }
}
function restoreThread() {
  const saved = threads[contextKey()]
  conversation.value = saved?.conversation || ''
  messages.value = saved?.messages || []
  error.value = ''
}
watch([branch, resource, period, model], (_value, old) => {
  if (restoring) return
  if (old)
    threads[JSON.stringify(old)] = {
      conversation: conversation.value,
      messages: messages.value.filter((m) => !m.pending).slice(-60),
    }
  restoreThread()
  persist()
})
watch(visible, (value) => {
  emit('visibility', value)
  if (!restoring) persist()
})
watch(permission, () => {
  controller?.abort()
  conversation.value = ''
  messages.value = []
  for (const k of Object.keys(threads)) delete threads[k]
  persist()
})
watch(
  () => props.branch,
  (value) => {
    if (!branch.value) branch.value = value
  },
)
onMounted(async () => {
  try {
    models.value = await api('/assistant/models')
    model.value = models.value.find((m) => m.default)?.id || 'local'
    const saved = JSON.parse(sessionStorage.getItem(storageKey.value) || 'null')
    if (saved?.permission === permission.value) {
      Object.assign(threads, saved.threads || {})
      const c = saved.context
      if (
        c &&
        props.branches.some((b) => b.branch_id === c[0]) &&
        models.value.some((m) => m.id === c[3])
      ) {
        ;[branch.value, resource.value, period.value, model.value] = c
        restoreThread()
      }
      visible.value = !!saved.visible
    }
  } catch (e) {
    error.value = e.message
  }
  await nextTick()
  restoring = false
  emit('visibility', visible.value)
})
onUnmounted(() => {
  if (sessionStorage.getItem('energy.token')) persist()
  controller?.abort()
  emit('visibility', false)
  window.removeEventListener('energy:assistant-settings-changed', refreshModels)
})
async function refreshModels() {
  try {
    models.value = await api('/assistant/models')
    if (!models.value.some((m) => m.id === model.value))
      model.value = models.value.find((m) => m.default)?.id || 'local'
  } catch (e) {
    error.value = e.message
  }
}
onMounted(() =>
  window.addEventListener('energy:assistant-settings-changed', refreshModels),
)
async function clear() {
  if (busy.value) return
  if (conversation.value) {
    try {
      await api(
        '/assistant/conversations/' + encodeURIComponent(conversation.value),
        { method: 'DELETE' },
      )
    } catch (e) {
      error.value = e.message
      return
    }
  }
  conversation.value = ''
  messages.value = []
  error.value = ''
  persist()
}
async function scroll() {
  await nextTick()
  if (log.value) log.value.scrollTop = log.value.scrollHeight
}
async function ask() {
  const text = question.value.trim()
  if (!text || busy.value || !branch.value || !period.value) return
  busy.value = true
  error.value = ''
  progress.value = 'Подключаюсь…'
  question.value = ''
  controller = new AbortController()
  messages.value.push({ question: text })
  const answer = {
    pending: true,
    reply: { answer: '', sources: [], notice: '' },
  }
  messages.value.push(answer)
  const target = messages.value[messages.value.length - 1]
  let completed = false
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
      conversation.value = event.data.conversation_id || ''
      completed = true
      persist()
      scroll()
    }
  }
  try {
    const path =
      branchPath(branch.value) +
      '/assistant?stream=1&resource_id=' +
      encodeURIComponent(resource.value) +
      '&period=' +
      encodeURIComponent(period.value)
    const res = await fetch('/api/v1' + path, {
      method: 'POST',
      headers: {
        ...authHeaders(),
        'Content-Type': 'application/json',
        Accept: 'text/event-stream',
      },
      body: JSON.stringify({
        question: text,
        model: model.value,
        conversation_id: conversation.value,
      }),
      signal: controller.signal,
    })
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
  } catch (e) {
    error.value =
      e.name === 'AbortError'
        ? 'Ответ остановлен. Повторите вопрос, чтобы продолжить.'
        : e.message
    if (!completed) {
      target.pending = false
      target.interrupted = true
      target.reply.notice =
        'Незавершённый ответ. Данные не изменены; подготовленные предложения можно проверить в журнале действий.'
    }
  } finally {
    busy.value = false
    progress.value = ''
    persist()
    scroll()
  }
}
function open(section) {
  emit('open', section, branch.value)
}
</script>
<template>
  <button
    v-if="!visible"
    type="button"
    class="quiet-button assistant-launch"
    @click="visible = true"
  >
    Помощник<span v-if="busy">: отвечает…</span>
  </button>
  <aside
    v-show="visible"
    class="assistant-panel"
    :class="{ 'context-open': settings }"
    aria-label="Помощник"
    :aria-busy="busy"
  >
    <header class="assistant-head">
      <div>
        <h2>Помощник</h2>
        <small>{{ activeName }}</small>
      </div>
      <button
        type="button"
        class="quiet-button"
        @click="visible = false"
        aria-label="Свернуть помощника"
      >
        Свернуть
      </button>
    </header>
    <div class="assistant-toolbar">
      <button
        class="quiet-button"
        type="button"
        @click="settings = !settings"
        :aria-expanded="settings"
      >
        Контекст и модель</button
      ><button
        class="quiet-button"
        type="button"
        :disabled="busy"
        @click="clear"
      >
        Новый диалог</button
      ><button class="quiet-button" type="button" @click="open('Эксплуатация')">
        Работы
      </button>
    </div>
    <div v-if="settings" class="assistant-context">
      <button type="button" class="quiet-button" @click="settings = false">
        Готово, вернуться к переписке
      </button>
      <label
        >Отделение<select v-model="branch" :disabled="busy">
          <option v-for="b in branches" :key="b.branch_id" :value="b.branch_id">
            {{ b.name }}
          </option>
        </select></label
      >
      <button
        v-if="branch !== props.branch"
        type="button"
        class="quiet-button"
        :disabled="busy"
        @click="branch = props.branch"
      >
        Использовать открытое отделение
      </button>
      <label
        >Ресурс<select v-model="resource" :disabled="busy">
          <option
            v-for="r in catalog?.resources"
            :key="r.resource_id"
            :value="r.resource_id"
          >
            {{ r.name }}
          </option>
        </select></label
      >
      <label
        >Месяц<input v-model="period" type="month" :disabled="busy"
      /></label>
      <label
        >Модель<select v-model="model" :disabled="busy">
          <option v-for="m in models" :key="m.id" :value="m.id">
            {{ m.name }}
          </option>
        </select></label
      >
      <p>
        {{
          remote
            ? 'Вопрос и необходимые данные отправляются настроенному провайдеру. Не вводите секреты.'
            : 'Режим данных без LLM: показывает факты сервиса, но не выполняет свободные запросы.'
        }}
      </p>
      <p>
        Для каждого контекста сохраняется отдельный диалог. Переходы по сайту не
        очищают переписку. Срок хранения задаёт администратор.
      </p>
    </div>
    <div ref="log" class="assistant-log" role="log" aria-label="Переписка">
      <div v-if="!messages.length" class="assistant-empty">
        <h3>С чего начать</h3>
        <p>
          Попросите проверить доступные отделения, объяснить рост расхода или
          подготовить плановую работу со сроком. Предложенные изменения вы
          проверите перед применением.
        </p>
      </div>
      <article
        v-for="(m, i) in messages"
        :key="i"
        :class="[
          'assistant-message',
          m.question ? 'user-message' : 'answer-message',
        ]"
      >
        <template v-if="m.question"
          ><strong>Вы</strong>
          <p>{{ m.question }}</p></template
        >
        <template v-else
          ><strong>Помощник</strong>
          <p class="assistant-answer">
            {{ m.reply.answer || (m.pending ? progress : 'Ответ не получен') }}
          </p>
          <small v-if="m.pending"
            >Черновик ответа, проверка ещё не завершена.</small
          >
          <p v-if="m.reply.notice" class="assistant-notice">
            {{ m.reply.notice }}
          </p>
          <AssistantSources
            :sources="m.reply.sources"
            :branches="branches"
            :branch="branch"
            :catalog="catalog"
            :pending="m.pending"
            @work="emit('work', $event)"
            @open="open"
        /></template>
      </article>
    </div>
    <form class="assistant-compose" @submit.prevent="ask">
      <p v-if="error" role="alert" class="notice notice-error">{{ error }}</p>
      <p v-if="busy" role="status">{{ progress }}</p>
      <label
        >Ваш вопрос<textarea
          v-model="question"
          rows="3"
          maxlength="1200"
          placeholder="Например: проверь расход воды и предложи дальнейшие действия"
          :disabled="busy"
          @keydown.ctrl.enter.prevent="ask"
        />
      </label>
      <div>
        <button type="submit" :disabled="busy || !question.trim() || !branch">
          Отправить</button
        ><button
          v-if="busy"
          type="button"
          class="quiet-button"
          @click="controller?.abort()"
        >
          Остановить</button
        ><small v-else>Ctrl + Enter</small>
      </div>
    </form>
  </aside>
</template>
<style scoped>
.assistant-launch {
  margin-bottom: 16px;
}
.assistant-panel {
  position: fixed;
  right: 0;
  top: 76px;
  bottom: 0;
  width: 410px;
  max-width: 100vw;
  z-index: 40;
  background: var(--surface, #fff);
  border-left: 1px solid var(--line, #dce2eb);
  display: flex;
  flex-direction: column;
  box-shadow: -4px 0 16px #102b5610;
}
.assistant-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  padding: 16px;
  border-bottom: 1px solid var(--line, #dce2eb);
  gap: 12px;
}
.assistant-head h2 {
  margin: 0 0 4px;
}
.assistant-head small {
  display: block;
  overflow-wrap: anywhere;
}
.assistant-toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  padding: 8px;
  border-bottom: 1px solid var(--line, #dce2eb);
}
.assistant-context {
  padding: 12px 16px;
  overflow-y: auto;
  max-height: 45vh;
  flex-shrink: 0;
  background: var(--blue-soft, #f0f5ff);
}
.assistant-context label {
  display: block;
  margin-bottom: 8px;
}
.assistant-context select,
.assistant-context input {
  width: 100%;
  min-width: 0;
}
.assistant-context p,
.assistant-notice {
  font-size: 12px;
  line-height: 1.5;
  color: var(--muted, #536276);
}
.assistant-log {
  flex: 1;
  overflow: auto;
  min-height: 80px;
  padding: 16px;
  overscroll-behavior: contain;
}
.assistant-message {
  overflow-wrap: anywhere;
  margin-bottom: 20px;
}
.assistant-message p {
  margin: 8px 0;
}
.user-message {
  background: var(--blue-soft, #f0f5ff);
  padding: 12px;
  border-radius: 6px;
}
.assistant-answer {
  white-space: pre-wrap;
  line-height: 1.6;
}
.assistant-empty p {
  line-height: 1.6;
}
.assistant-compose {
  padding: 12px 16px;
  border-top: 1px solid var(--line, #dce2eb);
  background: #fff;
}
.assistant-compose textarea {
  width: 100%;
  resize: vertical;
  min-height: 60px;
  max-height: 160px;
}
.assistant-compose > div {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-top: 8px;
}
.assistant-compose small {
  color: var(--muted, #536276);
}
@media (max-width: 760px) {
  .assistant-panel.context-open .assistant-log,
  .assistant-panel.context-open .assistant-compose {
    display: none;
  }
  .assistant-panel.context-open .assistant-context {
    flex: 1;
    max-height: none;
  }
  .assistant-panel {
    top: 0;
    width: 100%;
    z-index: 60;
  }
  .assistant-head {
    padding: 12px 16px;
  }
  .assistant-compose {
    padding-bottom: max(12px, env(safe-area-inset-bottom));
  }
}
</style>
