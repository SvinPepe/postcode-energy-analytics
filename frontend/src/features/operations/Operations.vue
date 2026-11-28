<script setup>
import { ref, onMounted } from 'vue'
import Button from 'primevue/button'
import { api, branchPath, resourceTitle, money, number } from '../../api'

const props = defineProps(['branch', 'role'])
const works = ref([]),
  current = ref({}),
  forms = ref({}),
  error = ref(''),
  loaded = ref(false),
  busy = ref(false),
  url = branchPath(props.branch)

async function load() {
  error.value = ''
  const list = await api(url + '/works')
  works.value = list
  const uniqueKeys = new Map()
  for (const w of list) {
    forms.value[w.work_id] = {
      assignee: w.assignee || '',
      due_date: w.due_date || '',
    }
    const key = w.current_calculation_ref
    const id = `${key.resource_id}|${key.period}`
    if (!uniqueKeys.has(id)) {
      uniqueKeys.set(id, key)
    }
  }
  const calcs = await Promise.all(
    [...uniqueKeys.entries()].map(async ([id, key]) => [
      id,
      await api(
        url +
          '/calculation?resource_id=' +
          encodeURIComponent(key.resource_id) +
          '&period=' +
          encodeURIComponent(key.period),
      ),
    ]),
  )
  const byKey = Object.fromEntries(calcs)
  const nextCurrent = {}
  for (const w of list) {
    const key = w.current_calculation_ref
    nextCurrent[w.work_id] = byKey[`${key.resource_id}|${key.period}`]
  }
  current.value = nextCurrent
  loaded.value = true
}

async function assign(w) {
  busy.value = true
  error.value = ''
  try {
    await api(url + '/works/' + w.work_id, {
      method: 'PATCH',
      body: forms.value[w.work_id],
    })
    await load()
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

onMounted(() => load().catch((e) => (error.value = e.message)))
</script>
<template>
  <p v-if="error" role="alert">{{ error }}</p>
  <div v-if="loaded && !works.length" class="panel">
    <h2>Заявок пока нет</h2>
    <p>
      Здесь появится заявка, когда региональный менеджер запросит проверку в
      разделе «Аналитика».
    </p>
  </div>
  <article v-for="w in works" :key="w.work_id" class="panel">
    <small
      >{{ w.status === 'requested' ? 'Ожидает назначения' : 'Назначена' }} ·
      {{ w.original_basis.period }}</small
    >
    <h2>Проверка · {{ resourceTitle(w.original_basis.resource_id) }}</h2>
    <p>{{ w.original_basis.recommendation }}</p>
    <div class="metrics">
      <div>
        <small>При запросе</small
        ><strong
          >{{ number(w.original_basis.actual_quantity) }}
          {{ w.original_basis.unit }}</strong
        >
      </div>
      <div>
        <small>Текущий расчёт</small
        ><strong
          >{{ number(current[w.work_id]?.quantity) }}
          {{ current[w.work_id]?.unit || w.original_basis.unit }}</strong
        >
      </div>
    </div>
    <p>Приоритет при запросе: {{ money(w.original_basis.priority_rub) }}</p>
    <p>
      Исполнитель: {{ w.assignee || 'Ожидает назначения' }} · Срок:
      {{ w.due_date || 'Ожидает назначения' }}
    </p>
    <form
      v-if="role === 'operations' && forms[w.work_id]"
      @submit.prevent="assign(w)"
      class="fields"
    >
      <label
        >Исполнитель<input
          v-model="forms[w.work_id].assignee"
          required /></label
      ><label
        >Срок<input
          type="date"
          v-model="forms[w.work_id].due_date"
          required /></label
      ><Button label="Назначить" type="submit" :disabled="busy" />
    </form>
  </article>
</template>
