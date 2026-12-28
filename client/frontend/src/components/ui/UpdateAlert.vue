<script setup>
import { ref, inject, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import Btn from '@/components/ui/Btn.vue'
import Icon from '@/components/ui/Icon.vue'

const checkEvery = 1000 * 60 * 60
const pollEvery = 1000 * 5
const giveUpAfter = 1000 * 60 * 20

const { t } = useI18n()
const api = inject('api')
const toast = inject('toast')
const events = inject('events')

const update = ref(null)
const updating = ref(false)
let checkTimer = null
let pollTimer = null
let stopListening = null

async function check() {
  if (updating.value || !api.auth.hasScope('settings.edit')) return
  const res = await api.settings.getUpdate(true)
  update.value = res && res.available && sessionStorage.getItem('updateLater') !== res.latest ? res : null
}

// the settings page found this update because somebody asked for it, so the question can come right away
function found(res) {
  if (updating.value) return
  sessionStorage.removeItem('updateLater')
  update.value = res
  ask()
}

function later() {
  sessionStorage.setItem('updateLater', update.value.latest)
  update.value = null
}

async function ask() {
  // the servers may have changed since the last check
  const current = await api.settings.getUpdate()
  const names = autoStart => current.running.filter(s => s.autoStart === autoStart).map(s => s.name).join(', ')
  const body = [t('update.ConfirmBody')]
  if (current.running.length === 0) body.push(t('update.NoneRunning'))
  if (names(true)) body.push(t('update.Restarted', { servers: names(true) }))
  if (names(false)) body.push(t('update.NotRestarted', { servers: names(false) }))

  events.emit(
    'confirm',
    { title: t('update.ConfirmTitle', { version: current.latest }), body: body.join('\n\n') },
    { text: t('update.Update'), icon: 'download', action: () => start(current.current) }
  )
}

async function start(oldVersion) {
  await api.settings.startUpdate()
  updating.value = true
  toast.success(t('update.Started'))

  const started = Date.now()
  pollTimer = setInterval(async () => {
    const res = await api.settings.getUpdate(true)
    if (res && res.current !== oldVersion) {
      clearInterval(pollTimer)
      window.location.reload()
    } else if (Date.now() - started > giveUpAfter) {
      clearInterval(pollTimer)
      updating.value = false
      toast.error(t('update.Failed'))
    }
  }, pollEvery)
}

onMounted(() => {
  check()
  checkTimer = setInterval(check, checkEvery)
  stopListening = events.on('update-found', found)
})

onUnmounted(() => {
  stopListening()
  clearInterval(checkTimer)
  clearInterval(pollTimer)
})
</script>

<template>
  <div v-if="update" class="update-alert" role="status">
    <icon name="download" />
    <span v-if="updating" class="text" v-text="t('update.InProgress', { version: update.latest })" />
    <template v-else>
      <span class="text">
        {{ t('update.Available', { version: update.latest }) }}
        <a :href="update.url" target="_blank" rel="noopener" v-text="t('update.Changes')" />
      </span>
      <btn variant="text" @click="later()" v-text="t('update.Later')" />
      <btn color="primary" @click="ask()" v-text="t('update.Update')" />
    </template>
  </div>
</template>

<style scoped>
.update-alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5em 1em;
  /* the page is a grid */
  grid-column: 1 / -1;
  align-self: start;
  margin: 1em 0 0;
  padding: 0.75em 1em;
  border: 2px solid var(--primary);
  border-radius: var(--border-radius);
}
.text {
  flex: 1 1 14em;
}
.update-alert .button {
  flex: 0 1 auto;
  width: auto;
  margin: 0;
}
.text a {
  white-space: nowrap;
}
</style>

<style>
/* the question has one line per kind of server */
.confirm-overlay .body {
  white-space: pre-line;
}
</style>
