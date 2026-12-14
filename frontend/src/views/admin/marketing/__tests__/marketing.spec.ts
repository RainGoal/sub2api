import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { reactive } from 'vue'
import messages from '@/i18n/locales/en/marketing'
import { apiClient } from '@/api/client'
import { marketing, marketingError, templates, type Campaign } from '@/api/admin/marketing'
import { createInput, localTime, preset, safeTarget, timestamp, validate } from '../model'
import UserImport from '../UserImport.vue'
import CanvasPreview from '../CanvasPreview.vue'
import CreativeEditor from '../CreativeEditor.vue'
import Simulation from '../Simulation.vue'
import Rules from '../Rules.vue'
import StatsPanel from '../StatsPanel.vue'
import OptOuts from '../OptOuts.vue'

vi.mock('@/api/client', () => ({ apiClient: { get: vi.fn(), post: vi.fn(), put: vi.fn() } }))
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showSuccess: vi.fn(),
    cachedPublicSettings: { community_contact: { items: [
      { group_number: 'old', enabled: false }, { group_number: 'general' },
      { group_number: 'sidebar', default_for: ['sidebar'], invite_url: 'https://example.test/' }
    ] } }
  })
}))
const global = { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { marketing: messages } } })] }
const get = vi.mocked(apiClient.get)
const post = vi.mocked(apiClient.post)
const put = vi.mocked(apiClient.put)
const user = { id: 4, email: 'user@example.test' }
const resolution = { data: { users: [user], errors: [] } }
beforeEach(() => vi.resetAllMocks())

describe('campaigns', () => {
  it('keeps card metadata optional and separate from the uploaded poster', async () => {
    const c = reactive(preset('cutout'))
    const wrapper = mount(CreativeEditor, {global, props:{modelValue:c, device:'desktop',lang:'zh-CN'}})
    expect(c.card).toBeUndefined()
    await wrapper.get('details input').setValue('领体验金')
    expect(c.card?.title['zh-CN']).toBe('领体验金')
    expect(c.title['zh-CN']).toBe('')
    expect(c.desktop.asset_id).toBeNull()
    expect(c.mobile.asset_id).toBeNull()
    expect(c.card?.asset_id).toBeNull()
  })

  it('keeps presets independent and checks both assets on publish', () => {
    const input = createInput()
    expect(input.trigger).toEqual({ type: 'first_entry', paths: [], delay_ms: 1000 })
    expect(input.frequency.max_impressions).toBe(1)
    expect(validate(input,true)).toBe('missing_start')
    input.starts_at = timestamp('2026-12-01T00:00')
    expect(input.starts_at).toBe('2026-11-30T16:00:00.000Z')
    expect(localTime(input.starts_at)).toBe('2026-12-01T00:00')
    for (const key of templates) {
      const c = input.creative = preset(key)
      expect(c.template).toBe(key)
      c.body = c.title = { 'zh-CN': '标题', 'en-US': 'Title' }
      c.desktop.asset_id = 8
      if (!['ticket','notice'].includes(key)) expect(validate(input,true)).toBe('needAssets')
      c.mobile.asset_id = 9
      expect(validate(input,true)).toBe('')
      expect(preset(key).desktop.asset_id).toBeNull()
    }
  })
  it.each(['poster','custom','cutout'] as const)('publishes %s with an image and a whole-image link only', async template => {
    const input = createInput()
    input.starts_at = timestamp('2026-12-01T00:00')
    const c = reactive(preset(template))
    input.creative = c
    c.desktop.asset_id = 12
    c.desktop.image_action = {type:'external',url:'https://example.org/'}
    const wrapper = mount(CreativeEditor,{global,props:{modelValue:c,device:'desktop',lang:'en-US'}})
    expect(wrapper.find('textarea').exists()).toBe(false)
    expect(validate(input,true)).toBe('needAssets')
    await wrapper.findAll('button').find(b=>b.text()===messages.applyMobile)!.trigger('click')
    expect(c.mobile.asset_id).toBe(12)
    expect(c.mobile.image_action).toEqual(c.desktop.image_action)
    expect(validate(input,true)).toBe('')
    c.template = 'image_text'
    expect(validate(input,true)).toBe('bilingual')
  })

  it('preserves optimistic versions and copies to a separate draft', async () => {
    const row = { ...createInput(), id: 42, version: 9, status: 'scheduled' } as Campaign
    post.mockResolvedValue({ data: { status: 'draft' } })
    expect((await marketing.copy(row,'new')).status).toBe('draft')
    expect(post).toHaveBeenCalledWith('/admin/marketing/campaigns/42/copy',{ version:9, name:'new' })
    await marketing.status(row,'pause')
    expect(post).toHaveBeenCalledWith('/admin/marketing/campaigns/42/status',{ version:9, action:'pause' })
    await marketing.status(row,'delete')
    expect(post).toHaveBeenCalledWith('/admin/marketing/campaigns/42/status',{ version:9, action:'delete' })
    put.mockResolvedValue({ data: row })
    await marketing.save(createInput(row),row)
    expect(put.mock.calls[0][1]).not.toHaveProperty('status')
    expect(put.mock.calls[0][1]).toHaveProperty('version',9)
    expect(marketingError({status:409},k=>k)).toBe('marketing.conflict')
  })
  it('rejects unsafe links and payment routes', () => {
    for (const url of ['https://%65xample.test/path', 'https://example.test/a%3Fb', 'https://example.test/%00']) {
      expect(safeTarget({type:'external',url})).toBe(false)
    }
    for (const url of ['//example.test','javascript:alert(1)','https://a:b@example.test','https://x/?next=evil','https://x/%5c','https://x/#test']) {
      expect(safeTarget({type:'external',url})).toBe(false)
    }
    expect(safeTarget({type:'external',url:'https://example.test/path'})).toBe(true)
    expect(safeTarget({type:'internal',url:'/payment/result'})).toBe(false)
  })
  it('normalizes drag and resize on the rendered canvas and keeps the QR square', async () => {
    const creative = reactive(preset('ticket'))
    const wrapper = mount(CanvasPreview, { global, props:{creative,device:'desktop',lang:'zh-CN',editable:true,selected:'group'} })
    const surface = wrapper.get('.surface')
    Object.assign(surface.element,{setPointerCapture:vi.fn(), getBoundingClientRect:()=>({width:240,height:200})})
    const qr = creative.desktop.elements[0]
    await wrapper.get('.qr').trigger('pointerdown',{button:0,clientX:84,clientY:60,pointerId:1})
    await surface.trigger('pointermove',{clientX:108,clientY:80,pointerId:1})
    expect(qr.x).toBeCloseTo(.45)
    expect(qr.y).toBeCloseTo(.4)
    await wrapper.get('.handle').trigger('pointerdown',{button:0,clientX:0,clientY:0,pointerId:2})
    await surface.trigger('pointermove',{clientX:300,clientY:300,pointerId:2})
    expect(qr.w * 480).toBeCloseTo(qr.h * 400)
    expect(qr.y + qr.h).toBeCloseTo(1)
    await wrapper.setProps({ device:'mobile', lang:'en-US' })
    expect(wrapper.text()).toContain('sidebar · Copy number')
    expect(wrapper.text()).toContain('Open invitation')
    expect(creative.mobile.elements[0].x).toBe(.30)
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(post).not.toHaveBeenCalled()
  })
  it('adds regions per device and rejects a failed upload', async () => {
    const modelValue = reactive(preset('cutout'))
    const wrapper = mount(CreativeEditor, {global,props:{modelValue,device:'desktop',lang:'en-US'}})
    await wrapper.findAll('button').find(b=>b.text().includes('Hotspot'))!.trigger('click')
    expect(modelValue.desktop.elements[0].type).toBe('hotspot')
    expect(modelValue.mobile.elements).toEqual([])
    const input = wrapper.get('input[type=file]')
    Object.defineProperty(input.element,'files',{value:[new File(['bad'],'a.png',{type:'image/png'})]})
    post.mockRejectedValue({status:415})
    await input.trigger('change')
    await flushPromises()
    expect(wrapper.text()).toContain(messages.badAsset)
    expect(modelValue.desktop.asset_id).toBeNull()
  })
  it('resets path and frequency for first entry',async()=>{
    const modelValue = reactive(createInput())
    const w = mount(Rules,{global,props:{modelValue}})
    const [,trigger,freq] = w.findAll('select')
    await trigger.setValue('page')
    await freq.setValue('daily')
    expect(modelValue.frequency.max_impressions).toBeNull()
    await trigger.setValue('first_entry')
    expect(modelValue.frequency.type).toBe('once')
    expect(modelValue.frequency.max_impressions).toBe(1)
  })
  it('confirms resolved IDs only, with duplicates and errors visible',async()=>{
    post.mockResolvedValue({data:{users:[user],errors:[{identifier:'unknown',reason:'not_found'}]}})
    const w = mount(UserImport,{global})
    await w.get('textarea').setValue('4, user@example.test\nunknown')
    await w.get('button').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('unknown')
    expect(w.text()).toContain('entries · 1')
    expect(w.emitted('add')).toBeUndefined()
    await w.get('.btn-primary').trigger('click')
    expect(w.emitted('add')).toEqual([[[4]]])
  })
  it('updates global opt-outs separately',async()=>{
    get.mockResolvedValue({data:{items:[user],pages:1,page:1}})
    put.mockResolvedValue({data:{user_ids:[4],marketing_opt_out:false}})
    const w = mount(OptOuts,{global})
    await flushPromises()
    await w.findAll('button').find(b=>b.text()==='Remove')!.trigger('click')
    expect(put).toHaveBeenCalledWith('/admin/marketing/opt-outs',{user_ids:[4],marketing_opt_out:false})
  })
  it('simulates the unsaved config without posting events and clears stale results',async()=>{
    post.mockResolvedValueOnce(resolution).mockResolvedValueOnce({data:{eligible:false,reason:'opt_out',creative:null}})
    const config = reactive(createInput())
    const w = mount(Simulation,{global,props:{config,id:20}})
    await w.get('input').setValue(user.email)
    await w.get('button').trigger('click')
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(2)
    expect(post).toHaveBeenLastCalledWith('/admin/marketing/simulate',expect.objectContaining({user_id:4,campaign_id:20,config}))
    expect(w.text()).toContain(messages.opt_out)
    await w.get('select').setValue('/keys')
    expect(w.text()).not.toContain(messages.opt_out)
  })
  it('uses summary counts and renders daily rates', async()=>{
    const summary = {impressions:2,clicks:1,closes:1,impression_users:1,click_users:1,close_users:1,click_rate:.5,close_rate:.5}
    get.mockResolvedValue({data:{summary,daily:[{...summary,date:'2026-12-01'}]}})
    const w = mount(StatsPanel,{global,props:{id:20}})
    await flushPromises()
    expect(w.text()).toContain('50.00%')
    expect(w.text()).toContain('2026-12-01')
    expect(w.findAll('tbody tr')).toHaveLength(2)
  })
})
