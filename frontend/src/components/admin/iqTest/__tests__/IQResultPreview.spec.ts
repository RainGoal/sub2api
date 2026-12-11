import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import { saveAs } from 'file-saver'
import IQResultPreview from '../IQResultPreview.vue'
import messages from '@/i18n/locales/en/admin/iqTests'

vi.mock('file-saver', () => ({ saveAs: vi.fn() }))

function preview(props: InstanceType<typeof IQResultPreview>['$props']) {
  return mount(IQResultPreview, {
    props,
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { admin: messages } } })],
      stubs: { teleport: true }
    }
  })
}

describe('IQ result preview', () => {
  it('uses an isolated image URL and escapes the source without mounting SVG markup', async () => {
    const artifact = '<svg xmlns="http://www.w3.org/2000/svg"><text x="0">鹈鹕</text><g><animateTransform attributeName="transform" type="rotate" values="0;360" dur="1s"/></g><script>evil()</script></svg>'
    const wrapper = preview({ artifact, mime: 'image/svg+xml', mode: 'svg' })
    const src = wrapper.get('img').attributes('src')
    expect(src).toMatch(/^data:image\/svg\+xml;base64,/)
    expect(new TextDecoder().decode(Uint8Array.from(atob(src.split(',')[1]), char => char.charCodeAt(0)))).toBe(artifact)
    expect(wrapper.find('svg').exists()).toBe(false)
    expect(wrapper.find('script').exists()).toBe(false)

    await wrapper.findAll('button')[1].trigger('click')
    expect(wrapper.get('.iq-canvas').classes()).toContain('iq-checkerboard')
    await wrapper.findAll('button')[0].trigger('click')
    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.get('pre').text()).toBe(artifact)
    expect(wrapper.find('script').exists()).toBe(false)
  })

  it('never treats raw upstream text or non-SVG artifact MIME as an SVG image', () => {
    const text = '<svg onload="evil()"></svg>'
    const wrapper = preview({ text, artifact: text, mime: 'text/plain', mode: 'svg' })
    expect(wrapper.get('pre').text()).toBe(text)
    expect(wrapper.find('img,svg').exists()).toBe(false)
  })

  it('renders HTML as a lazy, opaque sandbox and provides preview tools', async () => {
    const artifact = '<!DOCTYPE html><html><body><canvas width="100"></canvas></body></html>'
    const wrapper = preview({ artifact, mime: 'text/html', mode: 'html' })
    const button = (label: string) => wrapper.findAll('button').find(button => button.text() === label)!
    const iframe = wrapper.get('iframe')
    expect(iframe.attributes('srcdoc')).toBe(artifact)
    expect(iframe.attributes('sandbox')).toBe('')
    expect(iframe.attributes('sandbox')).not.toContain('allow-same-origin')
    expect(iframe.attributes('referrerpolicy')).toBe('no-referrer')
    expect(iframe.attributes('loading')).toBe('lazy')
    expect(iframe.classes()).toEqual(expect.arrayContaining(['aspect-[16/10]', 'min-h-[260px]', 'max-h-[440px]', 'w-full']))
    expect(wrapper.find('canvas').exists()).toBe(false)

    await button('Checkerboard canvas').trigger('click')
    expect(iframe.classes()).toContain('iq-checkerboard')
    await button('Expand preview').trigger('click')
    const dialog = wrapper.get('[role="dialog"]')
    expect(dialog.get('iframe').attributes('srcdoc')).toBe(artifact)
    expect(dialog.get('iframe').attributes('sandbox')).toBe('')
    await dialog.get('button').trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)

    await button('View source').trigger('click')
    expect(wrapper.find('iframe').exists()).toBe(false)
    expect(wrapper.get('pre').text()).toBe(artifact)
    await button('Download HTML').trigger('click')
    expect(saveAs).toHaveBeenCalledWith(expect.objectContaining({ type: 'text/html;charset=utf-8' }), 'iq-test-result.html')
    await button('Preview').trigger('click')
    expect(wrapper.get('iframe').attributes('srcdoc')).toBe(artifact)
    wrapper.unmount()
  })

  it('displays raw HTML replies without creating a frame when no artifact passed validation', () => {
    const text = '<img src="/unsafe">'
    const wrapper = preview({ text, mode: 'html' })
    expect(wrapper.get('pre').text()).toBe(text)
    expect(wrapper.find('iframe, img').exists()).toBe(false)
  })

  it('renders Markdown without active markup and formats JSON as escaped text', () => {
    const markdown = preview({ mode: 'markdown', text: '# A title\n\n**Safe**\n\n<img src="https://example.com/a" onerror="evil()"><svg><script>evil()</script></svg>' })
    expect(markdown.get('h1').text()).toBe('A title')
    expect(markdown.get('strong').text()).toBe('Safe')
    expect(markdown.find('img,svg,script,[onerror]').exists()).toBe(false)
    const json = preview({ mode: 'json', text: '{"value":"<script>evil()</script>"}' })
    expect(json.get('pre').text()).toBe('{\n  "value": "<script>evil()</script>"\n}')
    expect(json.find('script').exists()).toBe(false)
  })
})
