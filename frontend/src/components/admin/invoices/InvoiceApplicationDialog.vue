<template>
  <BaseDialog
    :show="applicationId !== null"
    :title="t('admin.invoices.detail.title')"
    width="extra-wide"
    :close-on-escape="!busy"
    :show-close-button="!busy"
    @close="requestClose"
  >
    <div v-if="loading && !app" class="space-y-3" role="status" data-testid="invoice-detail-loading">
      <div class="h-5 w-1/3 animate-pulse rounded bg-gray-200 dark:bg-dark-700"></div>
      <div class="h-20 animate-pulse rounded-xl bg-gray-100 dark:bg-dark-800"></div>
      <div class="h-48 animate-pulse rounded-xl bg-gray-100 dark:bg-dark-800"></div>
      <span class="sr-only">{{ t('common.loading') }}</span>
    </div>

    <div v-else-if="!app" class="flex flex-col items-center gap-3 py-10 text-center" data-testid="invoice-detail-error">
      <Icon :name="forbidden ? 'lock' : 'exclamationCircle'" size="xl" class="text-gray-400 dark:text-gray-500" />
      <p role="alert" class="max-w-md text-sm text-gray-600 dark:text-gray-300">{{ loadError || t('admin.invoices.detail.loadFailed') }}</p>
      <button v-if="!forbidden" type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="loadDetail">
        {{ t('common.tryAgain') }}
      </button>
    </div>

    <div v-else class="space-y-5" data-testid="invoice-detail">
      <!-- Summary -->
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="break-all font-mono text-base font-semibold text-gray-900 dark:text-white">{{ app.application_no }}</span>
            <button
              type="button"
              class="invoice-copy-btn"
              :title="t('admin.invoices.detail.copyField', { field: t('admin.invoices.fields.application_no') })"
              :aria-label="t('admin.invoices.detail.copyField', { field: t('admin.invoices.fields.application_no') })"
              @click="copy('application_no', app.application_no, t('admin.invoices.fields.application_no'))"
            >
              <Icon :name="copiedKey === 'application_no' ? 'check' : 'copy'" size="xs" />
            </button>
          </div>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.invoices.detail.submittedAt', { time: formatTime(app.created_at) }) }}
            <span aria-hidden="true">·</span>
            {{ t('admin.invoices.detail.applicant', { email: app.user_email || '—', id: app.user_id }) }}
          </p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <span class="badge" :class="app.invoice_type === 'special' ? 'badge-primary' : 'badge-gray'">
            {{ t(`admin.invoices.type.${app.invoice_type}`) }}
          </span>
          <InvoiceStatusBadge :status="app.status" />
        </div>
      </div>

      <dl class="grid grid-cols-2 gap-3 rounded-xl border border-gray-200 bg-gray-50 p-3 dark:border-dark-600 dark:bg-dark-800 sm:grid-cols-4">
        <div class="min-w-0">
          <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.detail.totalAmount') }}</dt>
          <dd class="mt-0.5 text-lg font-semibold tabular-nums text-gray-900 dark:text-white" data-testid="invoice-detail-total">
            {{ formatInvoiceCny(app.total_amount_cny) }}
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.detail.orderCount') }}</dt>
          <dd class="mt-0.5 text-lg font-semibold tabular-nums text-gray-900 dark:text-white">{{ app.order_count }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.detail.processedAt') }}</dt>
          <dd class="mt-1 text-sm text-gray-700 dark:text-gray-300">{{ formatTime(app.processed_at) }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-xs text-gray-500 dark:text-gray-400">
            {{ app.status === 'red_flushed' ? t('admin.invoices.detail.redFlushedAt') : t('admin.invoices.detail.issuedAt') }}
          </dt>
          <dd class="mt-1 text-sm text-gray-700 dark:text-gray-300">
            {{ formatTime(app.status === 'red_flushed' ? app.red_flushed_at : app.issued_at) }}
          </dd>
        </div>
      </dl>

      <div
        v-if="app.status === 'revision_required' && app.revision_reason"
        class="rounded-lg border border-purple-200 bg-purple-50 px-3 py-2.5 text-sm text-purple-800 dark:border-purple-900 dark:bg-purple-900/20 dark:text-purple-200"
      >
        <p class="font-medium">{{ t('admin.invoices.detail.revisionReason') }}</p>
        <p class="mt-0.5 whitespace-pre-wrap break-words">{{ app.revision_reason }}</p>
      </div>
      <div
        v-if="(app.status === 'cancelled' || app.status === 'red_flushed') && app.cancel_reason"
        class="rounded-lg border px-3 py-2.5 text-sm"
        :class="app.status === 'red_flushed'
          ? 'border-red-200 bg-red-50 text-red-800 dark:border-red-900 dark:bg-red-900/20 dark:text-red-200'
          : 'border-gray-200 bg-gray-50 text-gray-700 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300'"
      >
        <p class="font-medium">
          {{ app.status === 'red_flushed' ? t('admin.invoices.detail.redFlushReason') : t('admin.invoices.detail.cancelReason') }}
        </p>
        <p class="mt-0.5 whitespace-pre-wrap break-words">{{ app.cancel_reason }}</p>
      </div>

      <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <!-- Title -->
        <section class="min-w-0 rounded-xl border border-gray-200 dark:border-dark-600" aria-labelledby="invoice-title-heading">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-100 px-4 py-2.5 dark:border-dark-700">
            <h4 id="invoice-title-heading" class="flex items-center gap-2 text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('admin.invoices.detail.titleSection') }}
              <span class="badge badge-gray">{{ t(`admin.invoices.titleType.${app.title_type}`) }}</span>
            </h4>
            <button type="button" class="btn btn-secondary btn-sm" data-testid="invoice-copy-all" @click="copyAll">
              <Icon :name="copiedKey === 'all' ? 'check' : 'copy'" size="sm" class="mr-1" />
              {{ t('admin.invoices.detail.copyAll') }}
            </button>
          </div>
          <dl class="divide-y divide-gray-100 dark:divide-dark-700">
            <div v-for="field in titleFields" :key="field.key" class="flex items-start gap-3 px-4 py-2">
              <dt class="w-24 flex-shrink-0 pt-0.5 text-xs text-gray-500 dark:text-gray-400 sm:w-28">{{ field.label }}</dt>
              <dd
                class="min-w-0 flex-1 text-sm text-gray-900 [overflow-wrap:anywhere] dark:text-gray-100"
                :class="{ 'font-mono': field.mono, 'text-gray-400 dark:text-gray-500': !field.value }"
              >{{ field.value || '—' }}</dd>
              <button
                v-if="field.value"
                type="button"
                class="invoice-copy-btn"
                :title="t('admin.invoices.detail.copyField', { field: field.label })"
                :aria-label="t('admin.invoices.detail.copyField', { field: field.label })"
                :data-testid="`invoice-copy-${field.key}`"
                @click="copy(field.key, field.value, field.label)"
              >
                <Icon :name="copiedKey === field.key ? 'check' : 'copy'" size="sm" />
              </button>
            </div>
          </dl>
        </section>

        <!-- Delivery -->
        <section class="min-w-0 rounded-xl border border-gray-200 dark:border-dark-600" aria-labelledby="invoice-delivery-heading">
          <div class="border-b border-gray-100 px-4 py-2.5 dark:border-dark-700">
            <h4 id="invoice-delivery-heading" class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('admin.invoices.detail.deliverySection') }}
            </h4>
          </div>
          <div class="space-y-3 p-4">
            <dl class="space-y-2 text-sm">
              <div class="flex items-start gap-3">
                <dt class="w-24 flex-shrink-0 pt-0.5 text-xs text-gray-500 dark:text-gray-400 sm:w-28">{{ t('admin.invoices.fields.invoice_number') }}</dt>
                <dd class="min-w-0 flex-1 break-all font-mono text-gray-900 dark:text-gray-100">{{ app.invoice_number || '—' }}</dd>
                <button
                  v-if="app.invoice_number"
                  type="button"
                  class="invoice-copy-btn"
                  :aria-label="t('admin.invoices.detail.copyField', { field: t('admin.invoices.fields.invoice_number') })"
                  @click="copy('invoice_number', app.invoice_number, t('admin.invoices.fields.invoice_number'))"
                >
                  <Icon :name="copiedKey === 'invoice_number' ? 'check' : 'copy'" size="sm" />
                </button>
              </div>
              <div class="flex items-start gap-3">
                <dt class="w-24 flex-shrink-0 pt-0.5 text-xs text-gray-500 dark:text-gray-400 sm:w-28">{{ t('admin.invoices.fields.external_url') }}</dt>
                <dd class="min-w-0 flex-1 break-all">
                  <a
                    v-if="app.external_url"
                    :href="app.external_url"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="text-primary-600 hover:underline dark:text-primary-400"
                  >{{ app.external_url }}</a>
                  <span v-else class="text-gray-400 dark:text-gray-500">—</span>
                </dd>
              </div>
              <div v-if="app.admin_remark" class="flex items-start gap-3">
                <dt class="w-24 flex-shrink-0 pt-0.5 text-xs text-gray-500 dark:text-gray-400 sm:w-28">{{ t('admin.invoices.fields.admin_remark') }}</dt>
                <dd class="min-w-0 flex-1 whitespace-pre-wrap break-words text-gray-700 dark:text-gray-300">{{ app.admin_remark }}</dd>
              </div>
            </dl>

            <div class="rounded-lg border border-gray-200 p-3 dark:border-dark-600" data-testid="invoice-file-panel">
              <div class="flex flex-wrap items-start justify-between gap-2">
                <div class="min-w-0">
                  <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.invoices.file.title') }}</p>
                  <template v-if="app.file_name">
                    <p class="mt-0.5 truncate text-sm font-medium text-gray-900 dark:text-white" :title="app.file_name">{{ app.file_name }}</p>
                    <p class="text-xs text-gray-500 dark:text-gray-400">
                      {{ formatInvoiceFileSize(app.file_size) }} · {{ t('admin.invoices.file.uploadedAt', { time: formatTime(app.file_uploaded_at) }) }}
                    </p>
                    <p class="text-xs" :class="app.file_expired ? 'font-medium text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'">
                      {{ fileExpiryText }}
                    </p>
                  </template>
                  <p v-else class="mt-0.5 text-sm text-gray-500 dark:text-gray-400">{{ t('admin.invoices.file.none') }}</p>
                </div>
                <button
                  v-if="downloadable"
                  type="button"
                  class="btn btn-secondary btn-sm"
                  :disabled="!!busy"
                  data-testid="invoice-download"
                  @click="download"
                >
                  <Icon name="download" size="sm" class="mr-1" />
                  {{ busy === 'download' ? t('admin.invoices.file.downloading') : t('admin.invoices.file.download') }}
                </button>
              </div>
              <p v-if="downloadable && app.status !== 'issued'" class="mt-1 text-xs text-gray-400 dark:text-gray-500">
                {{ t('admin.invoices.file.previewHint') }}
              </p>

              <div v-if="canUpload" class="mt-3 space-y-2">
                <InvoiceFileDropzone v-model="selectedFile" :disabled="!!busy" :progress="uploadProgress" />
                <div v-if="selectedFile" class="flex flex-wrap items-center justify-end gap-2">
                  <span v-if="app.file_name" class="text-xs text-amber-700 dark:text-amber-300">{{ t('admin.invoices.file.replaceHint') }}</span>
                  <button type="button" class="btn btn-primary btn-sm" :disabled="!!busy" data-testid="invoice-upload" @click="uploadSelected">
                    {{ busy === 'upload' ? t('admin.invoices.file.uploading') : app.file_name ? t('admin.invoices.file.replace') : t('admin.invoices.file.upload') }}
                  </button>
                </div>
              </div>
              <p v-else-if="app.status === 'revision_required'" class="mt-2 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.invoices.file.revisionLocked') }}
              </p>
              <p v-if="fileError" role="alert" class="mt-2 text-xs text-red-600 dark:text-red-400" data-testid="invoice-file-action-error">
                {{ fileError }}
              </p>
            </div>
          </div>
        </section>
      </div>

      <section class="min-w-0" aria-labelledby="invoice-orders-heading">
        <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h4 id="invoice-orders-heading" class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('admin.invoices.orders.title', { count: app.orders?.length ?? 0 }) }}
          </h4>
          <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.orders.lockedHint') }}</span>
        </div>
        <div class="overflow-x-auto rounded-xl border border-gray-200 dark:border-dark-600">
          <table class="min-w-full divide-y divide-gray-200 text-sm dark:divide-dark-700" data-testid="invoice-orders-table">
            <thead class="bg-gray-50 text-xs text-gray-500 dark:bg-dark-800 dark:text-gray-400">
              <tr>
                <th scope="col" class="whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('admin.invoices.orders.orderNo') }}</th>
                <th scope="col" class="whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('admin.invoices.orders.type') }}</th>
                <th scope="col" class="whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('admin.invoices.orders.taxRate') }}</th>
                <th scope="col" class="whitespace-nowrap px-3 py-2 text-right font-medium">{{ t('admin.invoices.orders.invoiceAmount') }}</th>
                <th scope="col" class="whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('admin.invoices.orders.channel') }}</th>
                <th scope="col" class="whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('admin.invoices.orders.paidAt') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr
                v-for="order in app.orders ?? []"
                :key="order.order_id"
                :class="{ 'opacity-60': !order.is_active }"
                data-testid="invoice-order-row"
              >
                <td class="px-3 py-2 align-top">
                  <span class="block break-all font-mono text-xs text-gray-900 dark:text-gray-100">{{ order.out_trade_no }}</span>
                  <span class="text-xs text-gray-400 dark:text-gray-500">#{{ order.order_id }}</span>
                  <span v-if="!order.is_active" class="badge badge-gray ml-1">{{ t('admin.invoices.orders.released') }}</span>
                </td>
                <td class="whitespace-nowrap px-3 py-2 align-top">
                  <span class="badge" :class="order.order_type === 'subscription' ? 'badge-purple' : 'badge-primary'">
                    {{ t(`admin.invoices.orderType.${order.order_type}`) }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-3 py-2 align-top tabular-nums">
                  <span class="text-gray-900 dark:text-gray-100">{{ formatInvoicePercent(order.tax_rate) }}%</span>
                  <span v-if="orderTaxDetail(order)" class="block text-xs text-gray-400 dark:text-gray-500">{{ orderTaxDetail(order) }}</span>
                </td>
                <td class="whitespace-nowrap px-3 py-2 text-right align-top font-medium tabular-nums text-gray-900 dark:text-white">
                  {{ formatInvoiceCny(order.invoice_amount_cny) }}
                </td>
                <td class="px-3 py-2 align-top">
                  <span class="block text-gray-900 dark:text-gray-100">{{ order.provider_name || '—' }}</span>
                  <span class="text-xs text-gray-400 dark:text-gray-500">{{ paymentMethodLabel(order.payment_type) }}</span>
                </td>
                <td class="whitespace-nowrap px-3 py-2 align-top text-xs text-gray-600 dark:text-gray-300">{{ formatTime(order.paid_at) }}</td>
              </tr>
              <tr v-if="!(app.orders?.length)">
                <td colspan="6" class="px-3 py-6 text-center text-sm text-gray-500 dark:text-gray-400">{{ t('admin.invoices.orders.empty') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <section class="rounded-xl border border-gray-200 p-4 dark:border-dark-600" aria-labelledby="invoice-actions-heading" data-testid="invoice-actions">
        <h4 id="invoice-actions-heading" class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.invoices.actions.title') }}</h4>
        <p v-if="actions.length === 0" class="mt-1 text-sm text-gray-500 dark:text-gray-400">
          {{ t(`admin.invoices.actions.finalHint.${app.status}`) }}
        </p>
        <p v-else-if="app.status === 'revision_required'" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.invoices.actions.waitingForUser') }}
        </p>
        <div v-if="actions.length > 0" class="mt-3 flex flex-wrap gap-2">
          <button v-if="has('accept')" type="button" class="btn btn-primary btn-sm" :disabled="!!busy" data-testid="invoice-action-accept" @click="accept">
            {{ busy === 'accept' ? t('common.processing') : t('admin.invoices.actions.accept') }}
          </button>
          <button
            v-if="has('issue')"
            type="button"
            class="btn btn-sm"
            :class="app.status === 'processing' ? 'btn-primary' : 'btn-secondary'"
            :aria-expanded="activeForm === 'issue'"
            :disabled="!!busy"
            data-testid="invoice-action-issue"
            @click="openForm('issue')"
          >{{ issueButtonLabel }}</button>
          <button v-if="has('revision')" type="button" class="btn btn-secondary btn-sm" :aria-expanded="activeForm === 'revision'" :disabled="!!busy" data-testid="invoice-action-revision" @click="openForm('revision')">
            {{ t('admin.invoices.actions.revision') }}
          </button>
          <button v-if="has('redFlush')" type="button" class="btn btn-danger btn-sm" :aria-expanded="activeForm === 'redFlush'" :disabled="!!busy" data-testid="invoice-action-red-flush" @click="openForm('redFlush')">
            {{ t('admin.invoices.actions.redFlush') }}
          </button>
          <button v-if="has('cancel')" type="button" class="btn btn-secondary btn-sm" :aria-expanded="activeForm === 'cancel'" :disabled="!!busy" data-testid="invoice-action-cancel" @click="openForm('cancel')">
            {{ t('admin.invoices.actions.cancel') }}
          </button>
        </div>

        <div v-if="activeForm === 'issue'" class="mt-4 space-y-3 border-t border-gray-100 pt-4 dark:border-dark-700" data-testid="invoice-issue-form">
          <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
            <div class="min-w-0">
              <label for="invoice-issue-number" class="input-label">{{ t('admin.invoices.fields.invoice_number') }}</label>
              <input
                id="invoice-issue-number"
                v-model="issueForm.invoice_number"
                type="text"
                autocomplete="off"
                spellcheck="false"
                class="input font-mono"
                :class="{ 'input-error': issueErrors.invoice_number }"
                :placeholder="t('admin.invoices.actions.invoiceNumberPlaceholder')"
                :disabled="!!busy"
                data-testid="invoice-issue-number"
                @keydown.enter.prevent
              />
              <p v-if="issueErrors.invoice_number" class="mt-1 text-xs text-red-600 dark:text-red-400">
                {{ t('admin.invoices.actions.invoiceNumberTooLong', { max: MAX_INVOICE_NUMBER_CHARS }) }}
              </p>
              <p v-else-if="app.status === 'issued'" class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.invoices.actions.keepWhenBlank') }}</p>
            </div>
            <div class="min-w-0">
              <label for="invoice-issue-url" class="input-label">{{ t('admin.invoices.fields.external_url') }}</label>
              <input
                id="invoice-issue-url"
                v-model="issueForm.external_url"
                type="url"
                autocomplete="off"
                spellcheck="false"
                class="input"
                :class="{ 'input-error': issueErrors.external_url }"
                placeholder="https://"
                :disabled="!!busy"
                data-testid="invoice-issue-url"
                @keydown.enter.prevent
              />
              <p class="mt-1 text-xs" :class="issueErrors.external_url ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'">
                {{ issueErrors.external_url ? t('admin.invoices.actions.externalUrlInvalid') : t('admin.invoices.actions.externalUrlHint') }}
              </p>
            </div>
          </div>
          <div>
            <label for="invoice-issue-remark" class="input-label">{{ t('admin.invoices.fields.admin_remark') }}</label>
            <textarea
              id="invoice-issue-remark"
              v-model="issueForm.admin_remark"
              rows="2"
              class="input"
              :class="{ 'input-error': issueErrors.admin_remark }"
              :placeholder="t('admin.invoices.actions.remarkPlaceholder')"
              :disabled="!!busy"
            ></textarea>
            <p class="mt-1 text-xs" :class="issueErrors.admin_remark ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'">
              {{ issueErrors.admin_remark ? t('admin.invoices.actions.remarkTooLong', { max: MAX_INVOICE_REMARK_CHARS }) : app.status === 'issued' ? t('admin.invoices.actions.keepWhenBlank') : t('admin.invoices.actions.remarkHint') }}
            </p>
          </div>
          <p class="flex items-start gap-2 rounded-lg bg-gray-50 px-3 py-2 text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300">
            <Icon name="document" size="sm" class="mt-0.5 flex-shrink-0" />
            <span>{{ issueFileStatus }}</span>
          </p>
          <p
            class="flex items-start gap-2 text-xs"
            :class="app.status === 'issued' ? 'text-gray-500 dark:text-gray-400' : 'text-primary-700 dark:text-primary-300'"
          >
            <Icon name="mail" size="sm" class="mt-0.5 flex-shrink-0" />
            <span>
              {{ app.status === 'issued'
                ? t('admin.invoices.actions.updateNoEmail')
                : t('admin.invoices.actions.issueEmailNotice', { email: app.receiver_email }) }}
            </span>
          </p>
          <div class="flex flex-wrap justify-end gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="!!busy" @click="closeForm">{{ t('common.cancel') }}</button>
            <button type="button" class="btn btn-primary btn-sm" :disabled="!canSubmitIssue" data-testid="invoice-issue-submit" @click="submitIssue">
              {{ busy === 'issue' ? t('common.submitting') : app.status === 'issued' ? t('admin.invoices.actions.saveIssue') : t('admin.invoices.actions.confirmIssue') }}
            </button>
          </div>
        </div>

        <div
          v-if="activeForm === 'revision' || activeForm === 'cancel' || activeForm === 'redFlush'"
          class="mt-4 space-y-3 border-t border-gray-100 pt-4 dark:border-dark-700"
          :data-testid="`invoice-${activeForm}-form`"
        >
          <p
            class="rounded-lg border px-3 py-2 text-xs"
            :class="activeForm === 'revision'
              ? 'border-purple-200 bg-purple-50 text-purple-800 dark:border-purple-900 dark:bg-purple-900/20 dark:text-purple-200'
              : 'border-red-200 bg-red-50 text-red-800 dark:border-red-900 dark:bg-red-900/20 dark:text-red-200'"
          >
            {{ activeForm === 'revision'
              ? t('admin.invoices.actions.revisionNotice', { email: app.receiver_email })
              : activeForm === 'cancel'
                ? t('admin.invoices.actions.cancelNotice')
                : t('admin.invoices.actions.redFlushNotice') }}
          </p>
          <div>
            <label for="invoice-action-reason" class="input-label">
              {{ t(`admin.invoices.actions.reasonLabel.${activeForm}`) }}
              <span v-if="reasonRequired" class="text-red-500">*</span>
            </label>
            <textarea
              id="invoice-action-reason"
              v-model="reason"
              rows="3"
              class="input"
              :class="{ 'input-error': reasonTouched && reasonError }"
              :placeholder="t(`admin.invoices.actions.reasonPlaceholder.${activeForm}`)"
              :disabled="!!busy"
              data-testid="invoice-action-reason"
              @blur="reasonTouched = true"
            ></textarea>
            <div class="mt-1 flex flex-wrap justify-between gap-2 text-xs">
              <span :class="reasonTouched && reasonError ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'">
                {{ reasonTouched && reasonError ? t(`admin.invoices.actions.reasonErrors.${reasonError}`, { max: MAX_INVOICE_REASON_CHARS }) : reasonRequired ? t('admin.invoices.actions.reasonRequiredHint') : t('admin.invoices.actions.reasonOptionalHint') }}
              </span>
              <span class="tabular-nums text-gray-400 dark:text-gray-500">{{ countInvoiceChars(reason) }} / {{ MAX_INVOICE_REASON_CHARS }}</span>
            </div>
          </div>
          <label v-if="activeForm === 'redFlush'" class="flex items-start gap-2 text-sm text-red-700 dark:text-red-300">
            <input v-model="redFlushConfirmed" type="checkbox" class="mt-0.5 h-4 w-4 rounded border-gray-300 text-red-600 focus:ring-red-500" :disabled="!!busy" data-testid="invoice-red-flush-confirm" />
            <span>{{ t('admin.invoices.actions.redFlushConfirm') }}</span>
          </label>
          <div class="flex flex-wrap justify-end gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="!!busy" @click="closeForm">{{ t('common.cancel') }}</button>
            <button
              type="button"
              class="btn btn-sm"
              :class="activeForm === 'revision' ? 'btn-primary' : 'btn-danger'"
              :disabled="!canSubmitReason"
              data-testid="invoice-reason-submit"
              @click="submitReasonAction"
            >
              {{ busy ? t('common.submitting') : t(`admin.invoices.actions.submit.${activeForm}`) }}
            </button>
          </div>
        </div>

        <p v-if="actionError" role="alert" class="mt-3 text-sm text-red-700 dark:text-red-300" data-testid="invoice-action-error">{{ actionError }}</p>
      </section>
    </div>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="!!busy" data-testid="invoice-detail-close" @click="requestClose">
        {{ t('common.close') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import InvoiceStatusBadge from './InvoiceStatusBadge.vue'
import InvoiceFileDropzone from './InvoiceFileDropzone.vue'
import { invoiceErrorMessage, isInvoiceForbiddenError } from './invoiceErrors'
import { invoicePaymentMethodLabel } from './invoiceLabels'
import { useAppStore } from '@/stores'
import { useClipboard } from '@/composables/useClipboard'
import { extractApiErrorCode } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import { adminInvoicesAPI, type InvoiceApplication, type InvoiceApplicationOrder } from '@/api/admin/invoices'
import {
  MAX_INVOICE_NUMBER_CHARS,
  MAX_INVOICE_REASON_CHARS,
  MAX_INVOICE_REMARK_CHARS,
  canDownloadInvoice,
  countInvoiceChars,
  formatInvoiceCny,
  formatInvoiceFileSize,
  formatInvoicePercent,
  formatInvoiceTitleForCopy,
  invoiceActionsFor,
  validateInvoiceIssueInput,
  validateInvoiceReason,
  type InvoiceAdminAction
} from '@/utils/invoice'

type BusyAction = InvoiceAdminAction | 'download'
type FormKind = 'issue' | 'revision' | 'cancel' | 'redFlush'

const props = defineProps<{ applicationId: number | null }>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'changed', app: InvoiceApplication): void
}>()

const { t } = useI18n()
const appStore = useAppStore()
const { copyToClipboard } = useClipboard()

const app = ref<InvoiceApplication | null>(null)
const loading = ref(false)
const loadError = ref('')
const forbidden = ref(false)
const busy = ref<BusyAction | null>(null)
const activeForm = ref<FormKind | null>(null)
const actionError = ref('')
const fileError = ref('')
const reason = ref('')
const reasonTouched = ref(false)
const redFlushConfirmed = ref(false)
const issueForm = reactive({ invoice_number: '', external_url: '', admin_remark: '' })
const selectedFile = ref<File | null>(null)
const uploadProgress = ref<number | null>(null)
const copiedKey = ref('')
let copiedTimer: ReturnType<typeof setTimeout> | null = null
let loadSeq = 0

const actions = computed(() => (app.value ? invoiceActionsFor(app.value.status) : []))
const has = (action: InvoiceAdminAction) => actions.value.includes(action)
const canUpload = computed(() => has('upload'))
const downloadable = computed(() => !!app.value && canDownloadInvoice(app.value))
const reasonRequired = computed(() => activeForm.value === 'revision' || activeForm.value === 'redFlush')
const reasonError = computed(() => validateInvoiceReason(reason.value, reasonRequired.value))
const issueErrors = computed(() => validateInvoiceIssueInput(issueForm))
const canSubmitIssue = computed(() => !busy.value && Object.keys(issueErrors.value).length === 0)
const canSubmitReason = computed(() =>
  !busy.value && reasonError.value === '' && (activeForm.value !== 'redFlush' || redFlushConfirmed.value)
)

const issueButtonLabel = computed(() => {
  if (app.value?.status === 'pending') return t('admin.invoices.actions.issueDirect')
  if (app.value?.status === 'issued') return t('admin.invoices.actions.updateIssue')
  return t('admin.invoices.actions.issue')
})

const fileExpiryText = computed(() => {
  const current = app.value
  if (!current?.file_expires_at) return t('admin.invoices.file.noExpiry')
  const time = formatTime(current.file_expires_at)
  return current.file_expired ? t('admin.invoices.file.expiredAt', { time }) : t('admin.invoices.file.expiresAt', { time })
})

const issueFileStatus = computed(() => {
  if (selectedFile.value) return t('admin.invoices.actions.fileWillUpload', { name: selectedFile.value.name })
  if (app.value?.file_name) return t('admin.invoices.actions.fileAttached', { name: app.value.file_name })
  return t('admin.invoices.actions.fileMissing')
})

type TitleFieldKey = 'title_name' | 'tax_id' | 'receiver_email' | 'company_address' | 'company_phone' | 'bank_name' | 'bank_account'
const MONO_FIELDS = new Set<TitleFieldKey>(['tax_id', 'company_phone', 'bank_account'])
const COMPANY_ONLY_FIELDS = new Set<TitleFieldKey>(['tax_id', 'company_address', 'company_phone', 'bank_name', 'bank_account'])

function titleLabel(key: TitleFieldKey): string {
  if (key === 'title_name') {
    return app.value?.title_type === 'personal' ? t('admin.invoices.fields.personal_title_name') : t('admin.invoices.fields.title_name')
  }
  return t(`admin.invoices.fields.${key}`)
}

const titleFields = computed(() => {
  const current = app.value
  if (!current) return []
  const keys: TitleFieldKey[] = ['title_name', 'tax_id', 'receiver_email', 'company_address', 'company_phone', 'bank_name', 'bank_account']
  return keys
    // Personal titles carry no company details; skip those rows unless a value exists.
    .filter((key) => current.title_type !== 'personal' || !COMPANY_ONLY_FIELDS.has(key) || !!current[key])
    .map((key) => ({ key, label: titleLabel(key), value: (current[key] ?? '').trim(), mono: MONO_FIELDS.has(key) }))
})

function formatTime(value: string | null | undefined): string {
  return value ? formatDateTime(value) || '—' : '—'
}

function paymentMethodLabel(method: string): string {
  return invoicePaymentMethodLabel(t, method)
}

function orderTaxDetail(order: InvoiceApplicationOrder): string {
  if (order.order_type === 'balance' && order.tax_deduct_usd > 0) {
    return t('admin.invoices.orders.taxDeduct', { amount: `$${order.tax_deduct_usd.toFixed(2)}` })
  }
  if (order.order_type === 'subscription' && order.tax_surcharge_cny > 0) {
    return t('admin.invoices.orders.taxSurcharge', { amount: formatInvoiceCny(order.tax_surcharge_cny) })
  }
  return ''
}

async function copy(key: string, value: string, label: string) {
  const ok = await copyToClipboard(value, t('admin.invoices.detail.copied', { field: label }))
  if (!ok) return
  copiedKey.value = key
  if (copiedTimer) clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => { copiedKey.value = '' }, 1500)
}

function copyAll() {
  const current = app.value
  if (!current) return
  const labels = Object.fromEntries(titleFields.value.map((field) => [field.key, field.label])) as Record<TitleFieldKey, string>
  const text = formatInvoiceTitleForCopy(current, labels)
  if (text) void copy('all', text, t('admin.invoices.detail.copyAllLabel'))
}

function resetForms() {
  activeForm.value = null
  reason.value = ''
  reasonTouched.value = false
  redFlushConfirmed.value = false
  actionError.value = ''
  Object.assign(issueForm, { invoice_number: '', external_url: '', admin_remark: '' })
}

async function loadDetail() {
  const id = props.applicationId
  if (id === null) return
  const seq = ++loadSeq
  loading.value = true
  loadError.value = ''
  forbidden.value = false
  try {
    const detail = await adminInvoicesAPI.getApplication(id)
    if (seq === loadSeq) app.value = detail
  } catch (error) {
    if (seq !== loadSeq) return
    forbidden.value = isInvoiceForbiddenError(error)
    loadError.value = invoiceErrorMessage(error, t, t('admin.invoices.detail.loadFailed'))
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

watch(() => props.applicationId, (id) => {
  loadSeq++
  app.value = null
  loading.value = false
  loadError.value = ''
  fileError.value = ''
  selectedFile.value = null
  uploadProgress.value = null
  resetForms()
  if (id !== null) void loadDetail()
}, { immediate: true })

function openForm(kind: FormKind) {
  if (busy.value || !app.value) return
  if (activeForm.value === kind) {
    closeForm()
    return
  }
  resetForms()
  activeForm.value = kind
  if (kind === 'issue') {
    Object.assign(issueForm, {
      invoice_number: app.value.invoice_number ?? '',
      external_url: app.value.external_url ?? '',
      admin_remark: app.value.admin_remark ?? ''
    })
  }
}

function closeForm() {
  if (!busy.value) resetForms()
}

function requestClose() {
  if (!busy.value) emit('close')
}

function applyUpdate(updated: InvoiceApplication, successKey: string) {
  app.value = updated
  resetForms()
  emit('changed', updated)
  appStore.showSuccess(t(successKey))
}

function handleActionError(error: unknown) {
  actionError.value = invoiceErrorMessage(error, t, t('admin.invoices.actions.failed'))
  // Another administrator may have moved the application; show its current state.
  if (extractApiErrorCode(error) === 'INVOICE_INVALID_STATUS') {
    activeForm.value = null
    void loadDetail()
  }
}

async function accept() {
  const current = app.value
  if (busy.value || !current) return
  busy.value = 'accept'
  actionError.value = ''
  try {
    applyUpdate(await adminInvoicesAPI.accept(current.id), 'admin.invoices.actions.acceptSuccess')
  } catch (error) {
    handleActionError(error)
  } finally {
    busy.value = null
  }
}

async function submitReasonAction() {
  const current = app.value
  const kind = activeForm.value
  reasonTouched.value = true
  if (!current || !canSubmitReason.value || (kind !== 'revision' && kind !== 'cancel' && kind !== 'redFlush')) return
  const text = reason.value.trim()
  busy.value = kind
  actionError.value = ''
  try {
    if (kind === 'revision') {
      applyUpdate(await adminInvoicesAPI.requestRevision(current.id, text), 'admin.invoices.actions.revisionSuccess')
    } else if (kind === 'cancel') {
      applyUpdate(await adminInvoicesAPI.cancel(current.id, text), 'admin.invoices.actions.cancelSuccess')
    } else {
      applyUpdate(await adminInvoicesAPI.redFlush(current.id, text), 'admin.invoices.actions.redFlushSuccess')
    }
  } catch (error) {
    handleActionError(error)
  } finally {
    busy.value = null
  }
}

/** Upload the selected file and merge its metadata into the open application. */
async function uploadSelectedFile(id: number): Promise<void> {
  const file = selectedFile.value
  if (!file) return
  uploadProgress.value = 0
  try {
    const info = await adminInvoicesAPI.uploadFile(id, file, (percent) => { uploadProgress.value = percent })
    selectedFile.value = null
    if (app.value?.id === id) {
      app.value = { ...app.value, ...info, file_expired: false }
      emit('changed', app.value)
    }
  } finally {
    uploadProgress.value = null
  }
}

async function uploadSelected() {
  const current = app.value
  if (busy.value || !current || !selectedFile.value) return
  busy.value = 'upload'
  fileError.value = ''
  try {
    await uploadSelectedFile(current.id)
    appStore.showSuccess(t('admin.invoices.file.uploaded'))
  } catch (error) {
    fileError.value = invoiceErrorMessage(error, t, t('admin.invoices.file.uploadFailed'))
    if (extractApiErrorCode(error) === 'INVOICE_INVALID_STATUS') void loadDetail()
  } finally {
    busy.value = null
  }
}

async function submitIssue() {
  const current = app.value
  if (!current || !canSubmitIssue.value) return
  const wasIssued = current.status === 'issued'
  const input = {
    invoice_number: issueForm.invoice_number.trim(),
    external_url: issueForm.external_url.trim(),
    admin_remark: issueForm.admin_remark.trim()
  }
  busy.value = 'issue'
  actionError.value = ''
  fileError.value = ''
  let uploaded = false
  try {
    // A file picked in the delivery panel goes up first, so one click finishes the issue.
    if (selectedFile.value) {
      await uploadSelectedFile(current.id)
      uploaded = true
    }
    const updated = await adminInvoicesAPI.issue(current.id, input)
    applyUpdate(updated, wasIssued ? 'admin.invoices.actions.issueUpdated' : 'admin.invoices.actions.issueSuccess')
  } catch (error) {
    handleActionError(error)
    if (uploaded) appStore.showInfo(t('admin.invoices.actions.fileKeptAfterFailure'))
  } finally {
    busy.value = null
  }
}

async function download() {
  const current = app.value
  if (busy.value || !current) return
  busy.value = 'download'
  fileError.value = ''
  try {
    const { url } = await adminInvoicesAPI.getDownload(current.id)
    if (!url) throw new Error(t('admin.invoices.file.downloadFailed'))
    const link = document.createElement('a')
    link.href = url
    link.rel = 'noopener noreferrer'
    // Signed object URLs carry an attachment disposition and download in place;
    // an external delivery link is a web page, so open it in a new tab.
    if (current.external_url && url === current.external_url) link.target = '_blank'
    document.body.appendChild(link)
    link.click()
    link.remove()
  } catch (error) {
    fileError.value = invoiceErrorMessage(error, t, t('admin.invoices.file.downloadFailed'))
  } finally {
    busy.value = null
  }
}

onBeforeUnmount(() => {
  if (copiedTimer) clearTimeout(copiedTimer)
})
</script>

<style scoped>
.invoice-copy-btn {
  @apply inline-flex h-7 w-7 flex-shrink-0 items-center justify-center rounded-md text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-700 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary-500/40 dark:text-gray-500 dark:hover:bg-dark-700 dark:hover:text-gray-200;
}
</style>
