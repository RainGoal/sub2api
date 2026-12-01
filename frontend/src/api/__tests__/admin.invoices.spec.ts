import { beforeEach, describe, expect, it, vi } from 'vitest'
import { adminInvoicesAPI } from '../admin/invoices'

const { get, put, post } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, put, post } }))

describe('admin invoice API', () => {
  beforeEach(() => vi.clearAllMocks())

  it('reads and writes the config through its dedicated endpoints', async () => {
    get.mockResolvedValue({ data: { enabled: false, eligible_channels: [] } })
    put.mockResolvedValue({ data: { enabled: true } })
    post.mockResolvedValue({ data: { success: true } })
    const business = {
      enabled: true, normal_enabled: true, normal_tax_tiers: [{ min_amount: 0, tax_rate_percent: 6 }],
      special_enabled: false, special_tax_tiers: [], bonus_keep_percent: 0, channel_instance_ids: ['3'],
      exclusive_channels: true, max_orders_per_application: 50, notice_markdown: ''
    }
    const storage = {
      storage_source: 'custom' as const, storage_bucket: 'b', storage_prefix: 'invoices/', storage_endpoint: '',
      region: '', access_key_id: '', secret_access_key: '', force_path_style: false, file_retention_days: 30
    }

    await expect(adminInvoicesAPI.getConfig()).resolves.toMatchObject({ eligible_channels: [] })
    await adminInvoicesAPI.updateConfig(business)
    await adminInvoicesAPI.updateStorageConfig(storage)
    await adminInvoicesAPI.testStorage(storage)

    expect(get).toHaveBeenCalledWith('/admin/invoices/config')
    expect(put).toHaveBeenNthCalledWith(1, '/admin/invoices/config', business)
    expect(put).toHaveBeenNthCalledWith(2, '/admin/invoices/config/storage', storage, { timeout: 60000 })
    expect(post).toHaveBeenCalledWith('/admin/invoices/config/test-storage', storage, { timeout: 60000 })
  })

  it('drops empty list filters and keeps pagination', async () => {
    get.mockResolvedValue({ data: { items: [], total: 0, page: 1, page_size: 20, pages: 1, status_counts: {} } })
    await adminInvoicesAPI.listApplications({
      page: 2, page_size: 20, status: 'pending', invoice_type: '', user_email: ' ', title_keyword: ' 示例 '
    })
    expect(get).toHaveBeenCalledWith('/admin/invoices/applications', {
      params: { page: 2, page_size: 20, status: 'pending', title_keyword: '示例' }
    })
  })

  it('posts each state transition to its own route', async () => {
    post.mockResolvedValue({ data: { id: 9 } })
    get.mockResolvedValue({ data: { url: 'https://signed.example.com' } })
    await adminInvoicesAPI.accept(9)
    await adminInvoicesAPI.requestRevision(9, 'wrong tax id')
    await adminInvoicesAPI.issue(9, { invoice_number: 'N1', external_url: '', admin_remark: '' })
    await adminInvoicesAPI.cancel(9, '')
    await adminInvoicesAPI.redFlush(9, 'refund')
    await adminInvoicesAPI.getDownload(9)

    expect(post.mock.calls.map((call) => call[0])).toEqual([
      '/admin/invoices/applications/9/accept',
      '/admin/invoices/applications/9/request-revision',
      '/admin/invoices/applications/9/issue',
      '/admin/invoices/applications/9/cancel',
      '/admin/invoices/applications/9/red-flush'
    ])
    expect(post.mock.calls[1]![1]).toEqual({ reason: 'wrong tax id' })
    expect(post.mock.calls[3]![1]).toEqual({ reason: '' })
    expect(get).toHaveBeenCalledWith('/admin/invoices/applications/9/download')
  })

  it('uploads one multipart part named file and reports progress', async () => {
    post.mockImplementation(async (_url, _body, options) => {
      options.onUploadProgress({ loaded: 50, total: 100 })
      return { data: { file_name: 'a.pdf' } }
    })
    const progress = vi.fn()
    const file = new File(['%PDF-1.7'], 'a.pdf', { type: 'application/pdf' })
    await expect(adminInvoicesAPI.uploadFile(9, file, progress)).resolves.toEqual({ file_name: 'a.pdf' })

    const [url, body, options] = post.mock.calls[0]!
    expect(url).toBe('/admin/invoices/applications/9/file')
    expect(body).toBeInstanceOf(FormData)
    expect([...(body as FormData).keys()]).toEqual(['file'])
    expect(options.headers).toEqual({ 'Content-Type': 'multipart/form-data' })
    expect(progress).toHaveBeenCalledWith(50)
  })
})
