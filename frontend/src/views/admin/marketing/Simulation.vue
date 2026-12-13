<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { marketing, marketingError, type CampaignInput, type Simulation } from '@/api/admin/marketing'
import { localTime, paths, timestamp, validate } from './model'

const props = defineProps<{ config: CampaignInput, id?: number }>()
const { t, te } = useI18n()
const scene = reactive({ user: '', at: localTime(new Date().toISOString()), path: '/dashboard', login: true })
const result = ref<Simulation>()
const error = ref('')
const busy = ref(false)
let version = 0
watch([scene, () => props.config], () => {
  version++
  result.value = undefined
  error.value = ''
}, { deep: true })
async function simulate() {
  if (busy.value) return
  const issue = validate(props.config)
  result.value = undefined
  error.value = issue ? t('marketing.' + issue) : ''
  const at = timestamp(scene.at)
  if (issue || !at) return
  busy.value = true
  const current = version
  try {
    const lookup = await marketing.resolve([scene.user])
    if (current !== version) return
    if (!lookup.users.length) {
      error.value = t('marketing.' + (lookup.errors[0]?.reason || 'not_found'))
      return
    }
    const data = await marketing.simulate({
      user_id: lookup.users[0].id, campaign_id: props.id ?? null, config: props.config,
      at, path: scene.path, login: scene.login
    })
    if (current === version) result.value = data
  } catch (e) { if (current === version) error.value = marketingError(e, t) }
  finally { busy.value = false }
}
</script>

<template>
  <fieldset class="space-y-4" :disabled="busy">
    <p>{{ t('marketing.simHint') }}</p>
    <label class="block">{{ t('marketing.user') }}<input v-model.trim="scene.user" class="input"></label>
    <label class="block">{{ t('marketing.at') }}<input v-model="scene.at" type="datetime-local" class="input"></label>
    <label class="block">{{ t('marketing.page') }}
      <select v-model="scene.path" class="input"><option v-for="path in paths" :key="path">{{ path }}</option></select>
    </label>
    <label class="block"><input v-model="scene.login" type="checkbox"> {{ t('marketing.justLoggedIn') }}</label>
    <button class="btn btn-primary" :disabled="!scene.user || !scene.at" @click="simulate">{{ t('marketing.simulate') }}</button>
    <p v-if="error" class="text-red-500" role="alert">{{ error }}</p>
    <p v-if="result" role="status" class="font-medium" :class="result.eligible ? 'text-emerald-600' : 'text-amber-600'">
      {{ te('marketing.' + result.reason) ? t('marketing.' + result.reason) : result.reason }}
    </p>
  </fieldset>
</template>
