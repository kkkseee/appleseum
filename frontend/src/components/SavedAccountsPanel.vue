<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { apiErrorCode } from '../api/errors.ts'
import { api } from '../api/http.ts'
import type { Account, SavedAccount, SavedAccounts } from '../api/types.ts'
import { errorText, t } from '../i18n/index.ts'
import { region } from '../i18n/format.ts'
import Icon from './Icon.vue'
import ToggleSwitch from './ToggleSwitch.vue'

const emit = defineEmits<{ switched: [] }>()
const accounts = ref<SavedAccount[]>([])
const activeSessionId = ref('')
const loaded = ref(false)
const busy = ref(false)
const errorCode = ref('')

const active = computed(() =>
  accounts.value.find((item) => item.session_id === activeSessionId.value),
)

async function load() {
  try {
    const value = await api.get<SavedAccounts>('/accounts/saved')
    accounts.value = value.accounts ?? []
    activeSessionId.value = value.active_session_id ?? ''
    loaded.value = true
  } catch {
    // The panel stays hidden when saved sessions are unavailable.
  }
}

async function setPinned(sessionId: string, pinned: boolean) {
  if (busy.value) return
  busy.value = true
  errorCode.value = ''
  try {
    const value = await api.post<SavedAccounts>('/accounts/pin', { session_id: sessionId, pinned })
    accounts.value = value.accounts ?? []
    activeSessionId.value = value.active_session_id ?? activeSessionId.value
  } catch (e) {
    errorCode.value = apiErrorCode(e)
  } finally {
    busy.value = false
  }
}

function setPinnedActive(pinned: boolean) {
  if (active.value) return setPinned(active.value.session_id, pinned)
  return Promise.resolve()
}

async function switchTo(sessionId: string) {
  if (busy.value) return
  busy.value = true
  errorCode.value = ''
  try {
    await api.post<Account>('/accounts/switch', { session_id: sessionId })
    emit('switched')
    await load()
  } catch (e) {
    errorCode.value = apiErrorCode(e)
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<template>
  <section v-if="loaded && (active || accounts.length)" class="saved-accounts">
    <div v-if="active" class="saved-accounts-active">
      <ToggleSwitch
        :model-value="active.pinned"
        :label="t.accountSaveSession"
        @update:model-value="setPinnedActive"
      />
      <p class="muted saved-accounts-hint">{{ t.accountSavedSessionHint }}</p>
    </div>
    <div v-if="accounts.length" class="saved-accounts-list">
      <h3>{{ t.accountSavedList }}</h3>
      <ul>
        <li v-for="item in accounts" :key="item.session_id" class="saved-account-row">
          <div class="saved-account-info">
            <span class="saved-account-name">{{ item.name || item.email }}</span>
            <span class="muted saved-account-meta">
              {{ item.email }}
              <template v-if="item.country">· {{ region(item.country) }}</template>
            </span>
          </div>
          <span v-if="item.session_id === activeSessionId" class="saved-account-badge">
            {{ t.accountActive }}
          </span>
          <template v-else>
            <button
              type="button"
              class="primary"
              :disabled="busy"
              @click="switchTo(item.session_id)"
            >
              {{ t.accountSwitch }}
            </button>
            <button
              type="button"
              :disabled="busy"
              :aria-label="t.accountUnpin"
              :title="t.accountUnpin"
              @click="setPinned(item.session_id, false)"
            >
              <Icon name="trash" :size="16" />
            </button>
          </template>
        </li>
      </ul>
    </div>
    <p v-if="errorCode" class="muted saved-accounts-error">{{ errorText(errorCode) }}</p>
  </section>
</template>

<style>
.saved-accounts {
  display: grid;
  gap: var(--s3);
  margin-top: var(--s4);
  padding-top: var(--s4);
  border-top: 1px solid var(--subtle-line);
}
.saved-accounts-hint {
  font-size: var(--xs);
  margin: var(--s2) 0 0;
}
.saved-accounts-list h3 {
  font-size: var(--sm);
  margin: 0 0 var(--s2);
}
.saved-accounts-list ul {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: var(--s2);
}
.saved-account-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s2);
  padding: var(--s2) var(--s3);
  border: 1px solid var(--subtle-line);
  border-radius: var(--r2);
  background: var(--soft);
}
.saved-account-info {
  display: grid;
  gap: 2px;
  flex: 1;
  min-width: 160px;
}
.saved-account-name {
  font-size: var(--sm);
}
.saved-account-meta {
  font-size: var(--xs);
}
.saved-account-badge {
  font-size: var(--xs);
  color: var(--success);
  background: var(--success-bg);
  border-radius: var(--pill);
  padding: 2px var(--s2);
}
.saved-accounts-error {
  font-size: var(--xs);
  margin: 0;
}
</style>
