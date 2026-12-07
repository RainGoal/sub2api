<template>
  <div class="min-w-0">
    <p class="mb-1 font-medium text-gray-700 dark:text-gray-200">{{ title }}</p>
    <ul v-if="accounts.length" class="max-h-40 space-y-1 overflow-y-auto">
      <li v-for="account in accounts" :key="account.account_id" class="break-words">
        <span>{{ accountLabel(account) }}</span>
        <span v-if="account.reason" class="text-gray-600 dark:text-gray-400">
          · {{ reasonLabel(account.reason) }}
        </span>
      </li>
    </ul>
    <p v-else class="text-gray-500 dark:text-gray-400">{{ text('noAccounts') }}</p>
  </div>
</template>

<script setup lang="ts">
import type { MonitorProbeAccount } from '@/api/admin/channelMonitorDiagnostics'
import { useMonitorDiagnosticLabels } from './useMonitorDiagnostics'

defineProps<{
  title: string
  accounts: MonitorProbeAccount[]
}>()

const { text, accountLabel, reasonLabel } = useMonitorDiagnosticLabels()
</script>
