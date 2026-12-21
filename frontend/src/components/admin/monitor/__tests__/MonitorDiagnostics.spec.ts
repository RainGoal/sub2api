import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type {
  MonitorAccountAttribution,
  MonitorDiagnosticsResponse,
  MonitorProbeDiagnostic,
} from '@/api/admin/channelMonitorDiagnostics'
import messages from '@/i18n/locales/en'
import MonitorDiagnosticDetail from '../MonitorDiagnosticDetail.vue'
import MonitorDiagnosticsDrawer from '../MonitorDiagnosticsDrawer.vue'
import MonitorRunResultDialog from '../MonitorRunResultDialog.vue'
import MonitorUnstableAccountsDialog from '../MonitorUnstableAccountsDialog.vue'

const { getDiagnostics, listUnstableAccounts } = vi.hoisted(() => ({
  getDiagnostics: vi.fn(),
  listUnstableAccounts: vi.fn(),
}))

vi.mock('@/api/admin', () => ({ adminAPI: { channelMonitor: { getDiagnostics, listUnstableAccounts } } }))

const monitor: MonitorDiagnosticsResponse['monitor'] = {
  id: 42,
  name: 'Primary monitor',
  group_id: 2,
  group_name: 'Team',
  provider: 'openai',
  primary_model: 'gpt-4o',
  extra_models: ['gpt-4o-mini'],
  check_mode: 'probe',
}
const checkedAt = '2026-12-07T01:00:00Z'
const diagnostic: MonitorProbeDiagnostic = {
  version: 1,
  probe_id: 'probe-42',
  cause_code: 'degraded_by_failover',
  degraded_threshold_ms: 12000,
  attempt_timeout_ms: 10000,
  total_latency_ms: 12150,
  final_http_status: 200,
  attempts: [
    {
      seq: 2,
      account_id: 2,
      account_name: 'Fast fallback',
      priority: 2,
      duration_ms: 200,
      status_code: 200,
      outcome: 'success',
    },
    {
      seq: 1,
      account_id: 1,
      account_name: 'Slow upstream',
      priority: 1,
      duration_ms: 10000,
      status_code: 504,
      outcome: 'probe_timeout',
      failover_triggered: true,
    },
  ],
  pool_snapshot: {
    total_accounts: 3,
    schedulable_accounts: 3,
    model_supported_accounts: 2,
    filtered_model_unsupported: [{ account_id: 3, account_name: 'Other model', priority: 3, reason: 'model_unsupported' }],
  },
}
const impact: MonitorAccountAttribution = {
  account_id: 1,
  account_name: 'Slow upstream',
  account_type: 'oauth',
  priority: 1,
  degraded_impact_count: 1,
  degraded_impact_rate: 0.5,
  error_impact_count: 0,
  error_impact_rate: 0,
  probe_timeout_count: 1,
  upstream_error_count: 0,
  status_code_counts: { '504': 1 },
  final_success_count: 0,
  final_success_avg_ms: null,
  last_issue_at: checkedAt,
}

function makeResponse(): MonitorDiagnosticsResponse {
  return {
    monitor: { ...monitor, extra_models: [...monitor.extra_models] },
    coverage: {
      bound_group_id: 2,
      group_name: 'Team',
      single_point_risk: true,
      total_accounts: 3,
      schedulable_accounts: 2,
      model_supported_accounts: 1,
      covered_accounts: [{ account_id: 2, account_name: 'Fast fallback', priority: 2 }],
      excluded_accounts: diagnostic.pool_snapshot?.filtered_model_unsupported ?? [],
    },
    summary: { total_checks: 2, operational_count: 1, degraded_count: 1, error_count: 0, cause_code_counts: { degraded_by_failover: 1 } },
    account_attribution: [impact],
    items: [
      { id: 1, model: monitor.primary_model, status: 'degraded', latency_ms: 12150, ping_latency_ms: 100, message: '', checked_at: checkedAt, diagnostic },
      { id: 2, model: monitor.primary_model, status: 'operational', latency_ms: 100, ping_latency_ms: null, message: '', checked_at: checkedAt },
    ],
  }
}

function globalOptions() {
  return {
    plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: messages } })],
    stubs: { Teleport: true, RouterLink: RouterLinkStub },
  }
}

enableAutoUnmount(afterEach)

beforeEach(() => {
  getDiagnostics.mockReset().mockResolvedValue(makeResponse())
  listUnstableAccounts.mockReset().mockResolvedValue({ items: [{ ...impact, affected_monitors: [monitor] }] })
})

describe('MonitorDiagnosticsDrawer', () => {
  it('shows current coverage, attribution, timeline and legacy history', async () => {
    const wrapper = mount(MonitorDiagnosticsDrawer, {
      props: { monitor: { ...monitor, extra_models: [...monitor.extra_models] } },
      global: globalOptions(),
    })
    await flushPromises()

    expect(wrapper.get('[role="dialog"] .drawer-panel').exists()).toBe(true)
    expect(wrapper.text()).toContain('Model coverage has a single point of failure')
    expect(wrapper.text()).toContain('Unsupported by model mapping')
    expect(wrapper.text()).toContain('50.00%')
    expect(wrapper.text()).toContain('Failover increased total latency')
    expect(wrapper.text()).toContain('No diagnostic trace was recorded for this check.')
    const modelSelect = wrapper.get<HTMLSelectElement>('[data-testid="diagnostic-model"]')
    expect(modelSelect.element.selectedOptions[0].text.trim()).toBe(monitor.primary_model)
    expect(wrapper.getComponent(RouterLinkStub).props('to')).toEqual({
      name: 'AdminAccounts',
      query: { search: 'Slow upstream' },
    })

    await wrapper.get('[data-testid="diagnostic-window"]').setValue('7d')
    await wrapper.get('[data-testid="diagnostic-status"]').setValue('error')
    await modelSelect.setValue('gpt-4o-mini')
    await flushPromises()
    expect(getDiagnostics).toHaveBeenLastCalledWith(
      42,
      { window: '7d', status: 'error', model: 'gpt-4o-mini' },
      { signal: expect.any(AbortSignal) },
    )
  })

  it('discards a previous monitor request and shows a localized forbidden state', async () => {
    let resolveOldRequest!: (response: MonitorDiagnosticsResponse) => void
    getDiagnostics.mockImplementationOnce(() => new Promise(resolve => { resolveOldRequest = resolve }))
      .mockRejectedValueOnce({ status: 403 })
    const wrapper = mount(MonitorDiagnosticsDrawer, {
      props: { monitor },
      global: globalOptions(),
    })
    expect(wrapper.get('[role="status"]').text()).toContain('Loading')
    await wrapper.setProps({ monitor: { id: 43, name: 'Second monitor' } })
    resolveOldRequest(makeResponse())
    await flushPromises()

    expect(getDiagnostics.mock.calls[0][2].signal.aborted).toBe(true)
    expect(wrapper.get('[role="alert"]').text()).toBe('Your account cannot view probe diagnostics.')
    expect(wrapper.text()).not.toContain('Slow upstream')
  })
})

describe('MonitorDiagnosticDetail', () => {
  it('distinguishes an exhausted timeout pool from an old or incomplete snapshot', async () => {
    const pool = { ...diagnostic.pool_snapshot!, eligible_accounts: 1 }
    const d = { ...diagnostic, attempts: [], final_http_status: 503, cause_code: 'error_timeout_isolation' }
    const wrapper = mount(MonitorDiagnosticDetail, {
      props: { diagnostic: { ...d, pool_snapshot: { ...pool, after_timeout: 0, timeout_checked: true,
        filtered_timeout: [{ account_id: 7, account_name: 'Spare', priority: 1, reason: 'timeout_isolation' }] } } },
      global: globalOptions(),
    })
    expect(wrapper.text()).toContain('Timeout isolation removed all candidates')
    expect(wrapper.text()).toContain('0 eligible')
    expect(wrapper.text()).toContain('Isolated for timeouts in this group')
    await wrapper.setProps({ diagnostic: { ...d, pool_snapshot: pool } })
    expect(wrapper.text()).toContain('Older snapshot')
    await wrapper.setProps({ diagnostic: { ...d, pool_snapshot: { ...pool, timeout_checked: false } } })
    expect(wrapper.text()).toContain('Timeout isolation unknown')
  })

  it('shows attempts by sequence and distinguishes timeout HTTP 504 from an upstream failure', () => {
    const wrapper = mount(MonitorDiagnosticDetail, {
      props: { diagnostic },
      global: globalOptions(),
    })
    const steps = wrapper.findAll('ol > li')
    expect(steps[0].text()).toContain('Slow upstream')
    expect(steps[0].text()).toContain('10s per-account probe timeout')
    expect(steps[0].text()).toContain('HTTP 504')
    expect(steps[0].text()).toContain('Failover triggered')
    expect(steps[1].text()).toContain('Fast fallback')
    expect(wrapper.text()).toContain('Candidate pool at probe time')
    expect(wrapper.text()).toContain('Unsupported by model mapping')
  })

  it('shows the checker result when the local trace is unavailable', () => {
    const wrapper = mount(MonitorDiagnosticDetail, {
      props: { diagnostic: { ...diagnostic, external_endpoint: true, attempts: [], pool_snapshot: null } },
      global: globalOptions(),
    })
    expect(wrapper.text()).toContain('No local gateway trace was available.')
    expect(wrapper.find('ol').exists()).toBe(false)
  })
})

describe('MonitorUnstableAccountsDialog', () => {
  it('opens a ranked account’s affected monitor and refetches for a different time window', async () => {
    const wrapper = mount(MonitorUnstableAccountsDialog, { props: { show: true }, global: globalOptions() })
    await flushPromises()
    const affectedButton = wrapper.findAll('button').find(button => button.text() === monitor.name)
    await affectedButton?.trigger('click')
    expect(wrapper.emitted('diagnose')).toEqual([[monitor]])
    await wrapper.get('[data-testid="unstable-window"]').setValue('1h')
    await flushPromises()
    expect(listUnstableAccounts).toHaveBeenLastCalledWith(
      { window: '1h' },
      { signal: expect.any(AbortSignal) },
    )
  })
})

describe('MonitorRunResultDialog', () => {
  it('renders the shared trace for an immediate check', () => {
    const wrapper = mount(MonitorRunResultDialog, {
      props: {
        show: true,
        results: [
          { model: monitor.primary_model, status: 'degraded', latency_ms: 12150, ping_latency_ms: null, message: '', checked_at: checkedAt, diagnostic },
          { model: 'gpt-4o-mini', status: 'operational', latency_ms: 100, ping_latency_ms: null, message: '', checked_at: checkedAt },
        ],
      },
      global: globalOptions(),
    })
    expect(wrapper.findAllComponents(MonitorDiagnosticDetail)).toHaveLength(1)
    expect(wrapper.text()).toContain('10s per-account probe timeout')
  })
})
