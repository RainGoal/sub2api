<template>
  <div ref="container" class="relative min-w-0" @keydown.esc.stop="closeResults">
    <div v-if="modelValue.length" class="mb-2 flex flex-wrap gap-2">
      <span
        v-for="id in modelValue"
        :key="id"
        class="inline-flex max-w-full items-center gap-1.5 rounded-md bg-gray-100 px-2.5 py-1.5 text-xs text-gray-700 dark:bg-dark-600 dark:text-gray-200"
      >
        <span class="min-w-0 truncate font-medium" :title="accountLabel(id)">
          {{ accountLabel(id) }}
        </span>
        <span v-if="accounts[id]" class="shrink-0 text-gray-500 dark:text-gray-400">
          {{ accountType(accounts[id].type) }} · #{{ id }}
        </span>
        <button
          type="button"
          class="shrink-0 rounded text-gray-500 hover:text-red-600 dark:text-gray-400 dark:hover:text-red-400"
          :aria-label="`${t('admin.settings.openaiFastPolicy.removeAccount')} ${accountLabel(id)}`"
          @click="emit('update:modelValue', modelValue.filter((value) => value !== id))"
        >
          <Icon name="x" size="xs" :stroke-width="2" />
        </button>
      </span>
    </div>

    <div class="relative">
      <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
      <input
        v-model="query"
        type="search"
        autocomplete="off"
        class="input input-sm w-full pl-9"
        :aria-label="t('admin.settings.openaiFastPolicy.accountIds')"
        :placeholder="t('admin.settings.openaiFastPolicy.accountSearchPlaceholder')"
        @focus="search(0)"
        @input="search(300)"
      />
    </div>

    <div
      v-if="open"
      class="absolute z-50 mt-1 max-h-60 w-full overflow-auto rounded-lg border border-gray-200 bg-white shadow-lg dark:border-dark-600 dark:bg-dark-700"
    >
      <p v-if="statusText" role="status" class="px-4 py-3 text-sm text-gray-500 dark:text-gray-400">
        {{ statusText }}
      </p>
      <button
        v-for="account in available"
        v-else
        :key="account.id"
        type="button"
        class="flex w-full items-center justify-between gap-2 px-4 py-2 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-600"
        @click="select(account)"
      >
        <span class="min-w-0 truncate font-medium text-gray-900 dark:text-white" :title="account.name">
          {{ account.name }}
        </span>
        <span class="shrink-0 text-xs text-gray-500 dark:text-gray-400">
          {{ accountType(account.type) }} · #{{ account.id }}
        </span>
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { adminAPI } from "@/api/admin";
import Icon from "@/components/icons/Icon.vue";
import type { Account } from "@/types";

type AccountOption = Pick<Account, "id" | "name" | "type">;

const props = defineProps<{ modelValue: number[] }>();
const emit = defineEmits<{ "update:modelValue": [value: number[]] }>();
const { t } = useI18n();
const container = ref<HTMLElement | null>(null);
const query = ref("");
const open = ref(false);
const loading = ref(false);
const failed = ref(false);
const accounts = ref<Record<number, AccountOption>>({});
const results = ref<AccountOption[]>([]);
const pendingLookups = new Set<number>();
let timer: ReturnType<typeof setTimeout> | undefined;
let request: AbortController | undefined;

const available = computed(() => results.value.filter(({ id }) => !props.modelValue.includes(id)));
const statusText = computed(() => {
  if (loading.value) return t("common.loading");
  if (failed.value) return t("admin.settings.openaiFastPolicy.accountSearchError");
  if (available.value.length) return "";
  return t(query.value.trim()
    ? "admin.settings.openaiFastPolicy.accountSearchEmpty"
    : "admin.settings.openaiFastPolicy.accountListEmpty");
});

function accountLabel(id: number) {
  return accounts.value[id]?.name || t("admin.settings.openaiFastPolicy.accountIdFallback", { id });
}

function accountType(type: AccountOption["type"]) {
  if (type === "oauth") return t("admin.accounts.types.oauth");
  if (type === "apikey") return t("admin.accounts.apiKey");
  return type;
}

function rememberAccount({ id, name, type }: AccountOption) {
  accounts.value[id] = { id, name, type };
}

function closeResults() {
  open.value = false;
  clearTimeout(timer);
  request?.abort();
}

function search(delay: number) {
  clearTimeout(timer);
  request?.abort();
  const controller = new AbortController();
  request = controller;
  open.value = true;
  loading.value = true;
  failed.value = false;
  results.value = [];
  timer = setTimeout(async () => {
    try {
      const { items } = await adminAPI.accounts.list(
        1, 20, { platform: "openai", lite: "true", search: query.value.trim() || undefined },
        { signal: controller.signal },
      );
      if (!controller.signal.aborted) results.value = items;
    } catch {
      if (!controller.signal.aborted) failed.value = true;
    } finally {
      if (!controller.signal.aborted) loading.value = false;
    }
  }, delay);
}

function select(account: AccountOption) {
  if (props.modelValue.includes(account.id)) return;
  rememberAccount(account);
  emit("update:modelValue", [...props.modelValue, account.id]);
  query.value = "";
  closeResults();
}

function onOutsideClick(event: MouseEvent) {
  if (!container.value?.contains(event.target as Node)) closeResults();
}

watch(() => props.modelValue, (ids) => {
  for (const id of ids) {
    if (accounts.value[id] || pendingLookups.has(id)) continue;
    pendingLookups.add(id);
    void adminAPI.accounts.getById(id)
      .then(rememberAccount)
      .catch(() => {})
      .finally(() => pendingLookups.delete(id));
  }
}, { immediate: true });

onMounted(() => document.addEventListener("click", onOutsideClick));
onUnmounted(() => {
  closeResults();
  document.removeEventListener("click", onOutsideClick);
});
</script>
