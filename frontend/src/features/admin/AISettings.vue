<script setup>
import { ref, onMounted } from 'vue'
import { api, roles } from '../../api'
const state = ref(null),
  busy = ref(false),
  error = ref(''),
  notice = ref(''),
  catalogues = ref({})
const savedIds = ref([])
const roleIds = Object.keys(roles)
function normalizeSettings(next) {
  if (!next?.policy) return next
  const defaults = { ...(next.policy.defaults || {}) }
  for (const r of roleIds) {
    if (!defaults[r]) defaults[r] = 'local'
  }
  return { ...next, policy: { ...next.policy, defaults } }
}
const limits = [
  ['daily_calls', 'Обращений к модели в сутки', 1, 10000],
  ['max_steps', 'Шагов инструментов на вопрос', 2, 32],
  ['max_tokens', 'Токенов в ответе модели', 128, 8192],
  ['timeout_seconds', 'Время ответа, секунд', 10, 180],
  ['history_turns', 'Обменов репликами в контексте', 1, 50],
  ['retention_minutes', 'Хранить диалог, минут', 5, 10080],
]
async function load() {
  busy.value = true
  error.value = ''
  try {
    state.value = normalizeSettings(await api('/admin/assistant'))
    savedIds.value = state.value.models.map((m) => m.id)
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
onMounted(load)
async function save() {
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    state.value = normalizeSettings(
      await api('/admin/assistant', {
        method: 'PUT',
        body: state.value,
      }),
    )
    savedIds.value = state.value.models.map((m) => m.id)
    notice.value =
      'Настройки сохранены. Новые запросы используют обновлённые модели и правила.'
    window.dispatchEvent(new Event('energy:assistant-settings-changed'))
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
function add() {
  state.value.models.push({
    id: 'model-' + Date.now().toString(36),
    name: 'Новая модель',
    model: '',
    endpoint: 'https://ai.api.cloud.yandex.net/v1/chat/completions',
    folder: '',
    auth_scheme: 'Bearer',
    api_key: '',
    enabled: false,
    has_key: false,
    roles: [...roleIds],
  })
}
function preset(m, local) {
  m.endpoint = local
    ? 'http://host.docker.internal:11434/v1/chat/completions'
    : 'https://ai.api.cloud.yandex.net/v1/chat/completions'
  m.auth_scheme = 'Bearer'
  m.folder = ''
  m.api_key = ''
}
async function catalogue(m) {
  busy.value = true
  error.value = ''
  try {
    catalogues.value[m.id] = await api(
      '/admin/assistant/catalog/' + encodeURIComponent(m.id),
    )
    if (!catalogues.value[m.id].length)
      notice.value = 'Провайдер вернул пустой список моделей.'
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
function copy(m) {
  state.value.models.push({
    ...m,
    id: 'model-' + Date.now().toString(36),
    name: m.name + ' (копия)',
    api_key: '',
    source_id: m.id,
    roles: [...m.roles],
  })
}
</script>
<template>
  <section class="panel ai-settings" aria-label="Настройки ИИ">
    <h2>Помощник и модели</h2>
    <p>
      Модели назначаются ролям. Ключи хранятся зашифрованными на сервере и не
      возвращаются в браузер. Подготовка действий не расширяет обычные права
      пользователя.
    </p>
    <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
    <p v-if="notice" class="notice" role="status">{{ notice }}</p>
    <button v-if="!state" type="button" :disabled="busy" @click="load">
      {{ busy ? 'Загружаю…' : 'Повторить загрузку' }}
    </button>
    <form v-if="state" @submit.prevent="save">
      <fieldset :disabled="busy">
        <legend>Доступные модели</legend>
        <article
          v-for="(m, i) in state.models"
          :key="m.id"
          class="model-editor"
        >
          <div class="model-heading">
            <h3>{{ m.name || 'Модель' }}</h3>
            <label class="check"
              ><input type="checkbox" v-model="m.enabled" />Включена</label
            >
          </div>
          <div class="fields">
            <label
              >Название<input
                v-model="m.name"
                required
                maxlength="120" /></label
            ><label
              >Идентификатор настройки<input
                v-model="m.id"
                required
                maxlength="60"
            /></label>
          </div>
          <div class="preset-buttons">
            <button
              type="button"
              class="quiet-button"
              @click="preset(m, false)"
            >
              Yandex Cloud</button
            ><button
              type="button"
              class="quiet-button"
              @click="preset(m, true)"
            >
              Локальная модель (Ollama)
            </button>
          </div>
          <label
            >Адрес совместимого API<input
              v-model="m.endpoint"
              type="url"
              required
              placeholder="https://…/v1/chat/completions"
          /></label>
          <div class="fields">
            <label
              >Модель / URI<input
                v-model="m.model"
                :required="m.enabled"
                placeholder="gpt://folder-id/yandexgpt/latest" /></label
            ><label
              >Каталог Yandex Cloud<input
                v-model="m.folder"
                placeholder="folder-id" /></label
            ><label
              >Авторизация<select v-model="m.auth_scheme">
                <option>Bearer</option>
                <option>Api-Key</option>
              </select></label
            ><label
              >Ключ API<input
                v-model="m.api_key"
                type="password"
                autocomplete="new-password"
                :placeholder="
                  m.has_key
                    ? 'Сохранён. Пустое поле сохранит ключ'
                    : 'Новый ключ (не нужен для локальной модели)'
                "
            /></label>
          </div>
          <p class="help">
            Сначала сохраните выключенную настройку с адресом и ключом. Затем
            загрузите каталог, выберите модель, включите её и сохраните. Для
            Yandex нужны права на использование моделей и просмотр каталога.
            Произвольный сервер должен быть разрешён владельцем развёртывания.
          </p>
          <button
            type="button"
            class="quiet-button"
            :disabled="!savedIds.includes(m.id)"
            @click="catalogue(m)"
          >
            Загрузить список моделей
          </button>
          <p v-if="!savedIds.includes(m.id)" class="help">
            Загрузка каталога станет доступна после сохранения.
          </p>
          <label v-if="catalogues[m.id]?.length"
            >Выбор из каталога<select v-model="m.model">
              <option v-for="id in catalogues[m.id]" :key="id" :value="id">
                {{ id }}
              </option>
            </select></label
          >
          <fieldset class="role-options">
            <legend>Кому доступна</legend>
            <label v-for="r in roleIds" :key="r" class="check"
              ><input v-model="m.roles" type="checkbox" :value="r" />{{
                roles[r]
              }}</label
            >
          </fieldset>
          <div class="preset-buttons">
            <button type="button" class="quiet-button" @click="copy(m)">
              Добавить другую модель этого провайдера</button
            ><button
              type="button"
              class="quiet-button"
              @click="state.models.splice(i, 1)"
            >
              Удалить настройку
            </button>
          </div>
        </article>
        <p v-if="!state.models.length">
          Внешних моделей пока нет. Пользователям доступен режим данных без LLM.
        </p>
        <button
          type="button"
          @click="add"
          :disabled="state.models.length >= 24"
        >
          Добавить модель
        </button>
      </fieldset>
      <fieldset :disabled="busy">
        <legend>Модель по умолчанию для роли</legend>
        <div class="fields">
          <label v-for="r in roleIds" :key="r"
            >{{ roles[r]
            }}<select v-model="state.policy.defaults[r]">
              <option value="local">Данные сервиса без LLM</option>
              <option
                v-for="m in state.models.filter(
                  (m) => m.enabled && m.roles.includes(r),
                )"
                :key="m.id"
                :value="m.id"
              >
                {{ m.name }}
              </option>
            </select></label
          >
        </div>
      </fieldset>
      <fieldset :disabled="busy">
        <legend>Поведение и ограничения</legend>
        <div class="fields">
          <label v-for="[key, title, min, max] in limits" :key="key"
            >{{ title
            }}<input
              v-model.number="state.policy[key]"
              type="number"
              :min="min"
              :max="max"
              required
          /></label>
        </div>
        <label class="check"
          ><input
            v-model="state.policy.strict_numbers"
            type="checkbox"
          />Строгая проверка чисел: заменять неподтверждённый ответ исходными
          данными</label
        >
        <p class="help">
          Без строгого режима неподтверждённые числа отмечаются предупреждением.
          Сводки и расчёты остаются доступны под ответом.
        </p>
        <h3>Кто может готовить действия</h3>
        <div class="role-options">
          <label v-for="r in roleIds" :key="r" class="check"
            ><input
              v-model="state.policy.action_roles"
              type="checkbox"
              :value="r"
            />{{ roles[r] }}</label
          >
        </div>
        <p class="help">
          Роль всё равно должна иметь право на действие и выбранное отделение.
          Применение требует отдельного подтверждения.
        </p>
      </fieldset>
      <div class="preset-buttons">
        <button type="submit" :disabled="busy">
          {{ busy ? 'Сохраняю…' : 'Сохранить настройки' }}</button
        ><button
          class="quiet-button"
          type="button"
          :disabled="busy"
          @click="load"
        >
          Перечитать с сервера
        </button>
      </div>
    </form>
  </section>
</template>
<style scoped>
.ai-settings {
  max-width: 1100px;
}
.ai-settings fieldset {
  border: 1px solid var(--line, #dce2eb);
  border-radius: 6px;
  padding: 16px;
  margin: 20px 0;
}
.ai-settings legend {
  font-weight: 600;
  padding: 0 8px;
}
.ai-settings input:not([type='checkbox']),
.ai-settings select {
  width: 100%;
  min-width: 0;
}
.ai-settings label {
  display: block;
}
.ai-settings .check {
  display: flex;
  align-items: center;
  gap: 8px;
  line-height: 1.5;
}
.check input {
  width: 18px;
  height: 18px;
  flex-shrink: 0;
}
.model-editor {
  padding: 16px 0 24px;
  border-bottom: 1px solid var(--line, #dce2eb);
  margin-bottom: 16px;
}
.model-heading,
.preset-buttons {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}
.model-heading {
  justify-content: space-between;
}
.model-heading h3 {
  margin: 0;
}
.role-options {
  display: flex;
  gap: 12px;
  flex-wrap: wrap;
}
.fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
  gap: 12px;
  margin: 12px 0;
}
.help {
  font-size: 13px;
  color: var(--muted, #536276);
  line-height: 1.5;
}
@media (max-width: 600px) {
  .ai-settings fieldset {
    padding: 12px;
  }
  .fields {
    grid-template-columns: 1fr;
  }
}
</style>
