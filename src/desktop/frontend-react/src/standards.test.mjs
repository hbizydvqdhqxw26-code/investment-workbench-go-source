import assert from 'node:assert/strict'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import {runStandardsGate, checkVisualSpecContract} from '../tools/standards_gate.mjs'

const {g1, g2, g3, g4, errors} = runStandardsGate()

assert.equal(errors.length, 0, `工程与视觉标尺门禁失败:\n${errors.join('\n')}`)
console.log(
  `PASS standards_gate: WCAG ${g1.total} 组 ≥4.5:1 · 禁用紫 ${g2.length} · Hook 越序 ${g3.length} · 原生select ${g4.rawSelect.length} · PanelError ${g4.rawPanelError.length} · 上下文注释 ${g4.opaqueTotal}`,
)

test('caption floor covers views/panels and keeps exemptions confined to their element', t => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'caption-floor-'))
  t.after(() => fs.rmSync(root, {recursive: true, force: true}))
  const cases = [
    ['views/Example.tsx', '<span className="text-[9.5px]">标签</span>', 1],
    ['panels/example/Example.tsx', '<span className="text-[8px]">文字</span>\n<span className="text-[9px]">数字</span>', 2],
    ['views/Responsive.tsx', '<span className="text-[10px] @[440px]:text-[10.5px]">读数</span>', 0],
    ['views/Arrow.tsx', '<span><span className="text-[8px]">▼</span></span>\n<span className="text-[9px]">▲</span><span className="text-[9px]">文字</span>', 1],
    ['panels/superchartShowroom/DrawingLeftRail.tsx', `<span className="text-[8px]">{magnetMode === 'strong' ? '强' : '弱'}</span>\n<span className="text-[9px]">文字</span>`, 1],
    ['panels/superchartShowroom/RightDrawer.tsx', `<span className="text-[9px]">{btn.badge > 99 ? '99' : btn.badge}</span><span className="text-[9px]">回放</span>`, 1],
    ['views/NotExempt.tsx', `<span className="text-[9px]">{btn.badge > 99 ? '99' : btn.badge}</span>`, 1],
  ]
  for (const [relativePath, source, expected] of cases) {
    const file = path.join(root, relativePath)
    fs.mkdirSync(path.dirname(file), {recursive: true})
    fs.writeFileSync(file, source)
    const hits = checkVisualSpecContract([file], root).filter(hit => hit.includes('[7d]'))
    assert.equal(hits.length, expected, `${relativePath}: ${hits.join('; ')}`)
  }
})
