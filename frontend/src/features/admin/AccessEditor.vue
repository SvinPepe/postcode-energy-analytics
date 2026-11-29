<script setup>
import { computed, ref, watch } from 'vue'
import Button from 'primevue/button'
import { api, roles } from '../../api'

const props = defineProps(['branches', 'users'])
const emit = defineEmits(['saved'])
const userID = ref('')
const branchIDs = ref([])
const saving = ref(false)
const error = ref('')
const status = ref('')
const user = computed(() => props.users.find((account) => account.user_id === userID.value))
const available = computed(() => {
  if (!['regional_manager', 'operations'].includes(user.value?.role)) return props.branches
  return props.branches.filter((branch) => branch.region_id === user.value.region_id)
})

watch(userID, () => {
  branchIDs.value = [...(user.value?.branch_ids || [])]
  error.value = ''
  status.value = ''
})

async function save() {
  error.value = ''
  status.value = ''
  saving.value = true
  try {
    const saved = await api('/admin/users/' + encodeURIComponent(userID.value) + '/branch-access', {
      method: 'PUT',
      body: { branch_ids: branchIDs.value },
    })
    branchIDs.value = [...saved.branch_ids]
    emit('saved', saved)
    status.value = 'Доступ обновлён.'
  } catch (e) {
    error.value = e.message
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <form class="panel admin-panel" @submit.prevent="save">
    <h2>Доступ к отделениям</h2>
    <fieldset :disabled="saving">
      <div class="admin-grid">
        <label>Пользователь
          <select v-model="userID">
            <option value="">Выберите пользователя</option>
            <option v-for="account in users" :key="account.user_id" :value="account.user_id">
              {{ account.display_name === account.login ? account.login : account.display_name + ' · ' + account.login }}
            </option>
          </select>
        </label>
      </div>
      <template v-if="user">
        <p>{{ roles[user.role] }}<template v-if="!user.active"> · Вход отключён</template></p>
        <p v-if="!user.access_editable">Системному администратору доступны все отделения.</p>
        <template v-else>
          <p>Выбрано отделений — {{ branchIDs.length }}</p>
          <div v-if="available.length" class="admin-checklist" role="group" aria-label="Доступные отделения">
            <label v-for="branch in available" :key="branch.branch_id" class="admin-check">
              <input v-model="branchIDs" type="checkbox" :value="branch.branch_id" />
              <span>{{ branch.name }} · {{ branch.branch_id }}</span>
            </label>
          </div>
          <p v-else>В регионе пока нет отделений.</p>
          <div class="admin-actions"><Button label="Сохранить доступ" type="submit" :loading="saving" /></div>
        </template>
      </template>
    </fieldset>
    <p v-if="status" class="admin-result" role="status">{{ status }}</p>
    <p v-if="error" role="alert">{{ error }}</p>
  </form>
</template>
