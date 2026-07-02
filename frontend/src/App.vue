<script setup>
import { computed, onMounted, ref } from 'vue'
import { Cancel, Check, GetStatus, Patch, Play, SaveSettings } from '../wailsjs/go/main/App'
import { EventsOn } from '../wailsjs/runtime/runtime'

const status = ref({
  state: 'idle',
  message: 'Ready',
  progress: 0,
  manifestUrl: '',
  gameDir: '',
  version: '',
  totalFiles: 0,
  requiredFiles: 0,
  deleteFiles: 0,
  downloadBytes: 0
})
const manifestUrl = ref('')
const logs = ref([])
const autoPatch = ref(true)
const autoPlay = ref(false)
const showPatchText = ref(false)
const autoPatchPending = ref(false)

const busy = computed(() => status.value.state === 'checking' || status.value.state === 'patching')
const patchLabel = computed(() => busy.value ? 'Cancel' : 'Patch')
const progressValue = computed(() => Math.max(0, Math.min(100, status.value.progress || 0)))
const progressStyle = computed(() => ({ width: `${progressValue.value}%` }))

onMounted(async () => {
  EventsOn('patch:status', (next) => {
    const updated = { ...status.value, ...next }
    status.value = updated
    manifestUrl.value = status.value.manifestUrl

    if (autoPatchPending.value && updated.state === 'ready') {
      autoPatchPending.value = false
      if ((updated.requiredFiles || 0) > 0 || (updated.deleteFiles || 0) > 0) {
        if (!showPatchText.value) {
          showPatchText.value = true
        }
        Patch()
      }
    }
  })
  EventsOn('patch:log', (line) => {
    logs.value = [line, ...logs.value].slice(0, 80)
  })

  const initial = await GetStatus()
  status.value = { ...status.value, ...initial }
  manifestUrl.value = initial.manifestUrl

  if (autoPatch.value) {
    autoPatchPending.value = true
    await checkFiles()
  }
})

async function save() {
  await SaveSettings({
    manifestUrl: manifestUrl.value,
    gameDir: status.value.gameDir
  })
}

async function checkFiles() {
  await save()
  await Check()
}

async function patchFiles() {
  if (busy.value) {
    await Cancel()
    return
  }
  autoPatchPending.value = false
  showPatchText.value = true
  await save()
  await Patch()
}

async function playGame() {
  await Play()
}
</script>

<template>
  <main class="patcher-window">
    <section class="splash-frame" :class="{ 'show-output': showPatchText }">
      <div v-if="showPatchText" class="patch-output">
        <p v-if="logs.length === 0">{{ status.message }}</p>
        <p v-for="line in logs" :key="line">{{ line }}</p>
      </div>
    </section>

    <section class="bottom-area">
      <section class="controls-row">
        <button class="patch-button" @click="patchFiles">{{ patchLabel }}</button>

        <label class="check">
          <input v-model="autoPatch" type="checkbox" />
          <span>Auto Patch</span>
        </label>

        <label class="check">
          <input v-model="autoPlay" type="checkbox" />
          <span>Auto Play</span>
        </label>

        <button class="play-button" @click="playGame">Play</button>
      </section>

      <section class="progress-shell" :title="status.message">
        <div class="progress-fill" :style="progressStyle"></div>
      </section>
    </section>
  </main>
</template>
