import assert from 'node:assert/strict'
import {pathToFileURL} from 'node:url'

export async function checkComponentExamples(page, baseUrl) {
  await page.emulateMedia({reducedMotion: 'no-preference'})
  await page.setViewportSize({width: 1440, height: 1000})
  const errors = []
  const collectError = error => errors.push(error.message)
  page.on('pageerror', collectError)
  try {
    await page.goto(new URL('/component-examples.html', baseUrl).href)
    const tabs = page.getByRole('tablist', {name: '示例页签'})
    const quote = tabs.getByRole('tab', {name: '快照'})
    const detail = tabs.getByRole('tab', {name: '明细'})
    assert.equal(await tabs.getByRole('tab', {name: '待更新'}).isDisabled(), true)
    await quote.press('ArrowRight')
    assert.equal(await detail.evaluate(el => el === document.activeElement), true)
    assert.equal(await quote.getAttribute('aria-selected'), 'true')
    await detail.press('Enter')
    await page.getByRole('tabpanel', {name: '明细'}).waitFor()
    assert.equal(await detail.getAttribute('aria-selected'), 'true')

    const citation = page.getByRole('button', {name: '引用原文'})
    await citation.press('Enter')
    const link = page.getByRole('link', {name: '查看示例原文'})
    await link.waitFor()
    await page.keyboard.press('Tab')
    assert.equal(await link.evaluate(el => el === document.activeElement), true)
    await page.keyboard.press('Escape')
    await link.waitFor({state: 'detached'})
    assert.equal(await citation.evaluate(el => el === document.activeElement), true)

    const more = page.getByRole('button', {name: '更多口径'})
    await more.press('Enter')
    const dialog = page.getByRole('dialog', {name: '行情口径操作'})
    await dialog.waitFor()
    assert.equal(await dialog.getAttribute('id'), await more.getAttribute('aria-controls'))
    assert.equal(await more.getAttribute('aria-expanded'), 'true')
    assert.equal(await dialog.evaluate(el => el === document.activeElement), true)
    await page.keyboard.press('Tab')
    const done = dialog.getByRole('button', {name: '完成'})
    assert.equal(await done.evaluate(el => el === document.activeElement), true)
    await page.keyboard.press('Escape')
    await dialog.waitFor({state: 'detached'})
    assert.equal(await more.getAttribute('aria-expanded'), 'false')
    await page.waitForFunction(() => document.activeElement?.textContent?.trim() === '更多口径')

    const readout = page.locator('[data-legend-example="wide"]')
    const average = readout.getByRole('button', {name: '均价', exact: true})
    const geometry = () => readout.evaluate(el => {
      const nodes = el.querySelectorAll('.quote-headline-price, .quote-headline-change, button')
      return Array.from(nodes, node => {
        const {x, y, width, height} = node.getBoundingClientRect()
        return [x, y, width, height]
      })
    })
    const baseline = await geometry()
    assert.equal(baseline.length, 3)
    const scenarios = page.getByRole('group', {name: '读数场景'})
    for (const [name, price, avg] of [
      ['长读数', '1,234.56', '1,233.90'],
      ['缺读数', '—', '—'],
      ['常规读数', '23.60', '23.43'],
    ]) {
      await scenarios.getByRole('button', {name}).click()
      assert.equal(await readout.locator('.quote-headline-price').innerText(), price)
      assert.equal(await average.getAttribute('aria-description'), avg)
      assert.deepEqual(await geometry(), baseline)
    }
    await average.press('Space')
    assert.equal(await average.getAttribute('aria-pressed'), 'false')
    assert.equal(await average.evaluate(el => el === document.activeElement), true)
    const motionDuration = el => getComputedStyle(el).transitionDuration.split(',').some(duration => parseFloat(duration) > 0)
    assert.equal(await average.evaluate(motionDuration), true)
    await page.emulateMedia({reducedMotion: 'reduce'})
    assert.equal(await average.evaluate(motionDuration), false)
    await average.press('Enter')
    assert.equal(await average.getAttribute('aria-pressed'), 'true')

    await page.setViewportSize({width: 320, height: 900})
    await page.getByRole('button', {name: '深色', exact: true}).click()
    assert.equal(await page.locator('html').getAttribute('data-theme'), 'dark')
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true)
    const narrowAverage = page.locator('[data-legend-example="narrow"]').getByRole('button', {name: '均价', exact: true})
    assert.equal(await narrowAverage.isVisible(), true)
    await narrowAverage.press('Enter')
    assert.equal(await narrowAverage.getAttribute('aria-pressed'), 'false')

    // 提示有延迟。选好分钟点后马上清空序列，旧提示应在改画布之前取消。
    const minute = page.getByRole('region', {name: '分时图'})
    await minute.getByRole('slider', {name: '分时', exact: true}).press('Home')
    await minute.getByRole('button', {name: '空序列'}).press('Enter')
    await minute.getByText('暂无分时数据').waitFor()
    await page.waitForTimeout(1100)
    assert.deepEqual(errors, [])
  } finally {
    page.off('pageerror', collectError)
  }
}

export async function checkMinuteSectorOverlay(page, baseUrl) {
  await page.setViewportSize({width: 1760, height: 1040})
  await page.goto(new URL('/component-workbench.html', baseUrl).href)
  await page.getByRole('button', {name: '联动组板块', exact: true}).click()
  await page.getByRole('option', {name: /半导体/}).click()
  await page.getByRole('button', {name: '联动组标的', exact: true}).click()
  await page.getByRole('option', {name: /中际旭创/}).click()

  const minute = page.getByRole('slider', {name: '分时 中际旭创', exact: true})
  await minute.waitFor()
  const chart = minute.locator('../..')
  const add = chart.getByRole('button', {name: '叠加板块', exact: true})
  const semiconductor = chart.getByRole('button', {name: /^半导体/})
  const quote = chart.locator('.quote-headline-price')
  assert.equal(await quote.innerText(), '453.60')
  assert.equal(await semiconductor.count(), 0)
  assert.equal(await chart.getByRole('button', {name: '创业板指', exact: true}).count(), 0)

  await add.press('Enter')
  const dialog = page.getByRole('dialog', {name: '选择对照板块'})
  await page.waitForFunction(() => document.activeElement?.getAttribute('aria-label') === '搜索板块')
  await page.keyboard.type('光模块')
  const option = dialog.getByRole('button', {name: /^光模块/})
  await option.waitFor()
  await page.keyboard.press('Tab')
  assert.equal(await option.evaluate(el => el === document.activeElement), true)
  await page.keyboard.press('Enter')

  const overlay = chart.getByRole('button', {name: '光模块', exact: true})
  await overlay.waitFor()
  assert.equal(await overlay.getAttribute('aria-description'), '+4.26%')
  assert.equal(await overlay.getAttribute('aria-pressed'), 'true')
  assert.equal(await quote.innerText(), '453.60')
  assert.equal(await semiconductor.count(), 0)
  await overlay.press('Space')
  assert.equal(await overlay.getAttribute('aria-pressed'), 'false')

  await chart.getByRole('button', {name: '更换或移除对照板块'}).press('Enter')
  await dialog.getByRole('button', {name: '移除对照'}).click()
  await add.waitFor()
  assert.equal(await add.evaluate(el => el === document.activeElement), true)
  assert.equal(await overlay.count(), 0)
}

export async function checkMinuteArchive(page, baseUrl) {
  await page.setViewportSize({width: 1440, height: 950})
  await page.goto(new URL('/component-workbench.html?scenario=archive', baseUrl).href)
  const minute = page.getByRole('slider', {name: '分时 中际旭创', exact: true})
  await minute.waitFor()
  const chart = minute.locator('../..')
  const price = chart.locator('.quote-headline-price')
  assert.equal(await price.innerText(), '670.00')
  assert.equal(await chart.locator('.quote-headline-change').innerText(), '+1.99%')
  assert.equal(await chart.getByRole('button', {name: '昨收'}).getAttribute('aria-description'), '656.94')
  await chart.getByRole('button', {name: /腾讯归档.*2026-10-16/}).waitFor()
  await chart.getByText('241 点 · 分时', {exact: true}).waitFor()
  assert.equal(await chart.locator('[data-minute-marks]').count(), 0)
  await minute.press('Home')
  assert.equal(await price.innerText(), '676.00')
  await minute.press('End')
  assert.equal(await price.innerText(), '670.00')

  await chart.getByRole('button', {name: '叠加板块'}).click()
  await page.getByRole('searchbox', {name: '搜索板块'}).fill('光模块')
  await page.getByRole('dialog', {name: '选择对照板块'}).getByRole('button', {name: /^光通信模块/}).click()
  await chart.getByText('光通信模块 · 归档无同日分时', {exact: true}).waitFor()
  assert.equal(await chart.getByRole('button', {name: '光通信模块', exact: true}).count(), 0)
  assert.equal(await price.innerText(), '670.00')

  await page.getByRole('button', {name: '返回演示', exact: true}).click()
  await page.waitForFunction(() => document.querySelector('.quote-headline-price')?.textContent === '453.60')
  await page.getByRole('button', {name: '数据状态样例'}).click()
  await page.getByRole('option', {name: /真实分时回放/}).click()
  await minute.waitFor()
  assert.equal(await price.innerText(), '670.00')
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [baseUrl = 'http://127.0.0.1:5180', playwrightModule = 'playwright', executablePath] = process.argv.slice(2)
  const {chromium} = await import(playwrightModule)
  const browser = await chromium.launch({headless: true, executablePath})
  try {
    const page = await browser.newPage()
    await checkComponentExamples(page, baseUrl)
    console.log('PASS 组件示例：读数位置、显隐、键盘、浮层、减少动效及窄屏暗色')
    await checkMinuteSectorOverlay(page, baseUrl)
    console.log('PASS 分时板块对照：默认空、搜索、手动叠加、显隐、移除')
    await checkMinuteArchive(page, baseUrl)
    console.log('PASS 真实分时回放：原始读数、分钟光标、同日缺档、切换隔离')
  } finally {
    await browser.close()
  }
}
