import { expect, test } from 'bun:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { EngagementNotesDisplay } from './engagement-notes.tsx'

const render = (notes) => renderToStaticMarkup(createElement(EngagementNotesDisplay, { notes }))

test('engagement notes render editor underline around formatted text', () => {
  expect(render('Before <u>underlined **and strong**</u> after')).toContain('<u>underlined <strong>and strong</strong></u>')
})

test('other raw HTML, unpaired tags and code stay literal', () => {
  const html = render('`<u>code</u>` <u class="custom">attribute</u> <u>unpaired <i>raw</i>')
  expect(html).not.toContain('<u>')
  expect(html).not.toContain('<i>')
  expect(html).toContain('<code>&lt;u&gt;code&lt;/u&gt;</code>')
  expect(html).toContain('&lt;i&gt;raw&lt;/i&gt;')
})
