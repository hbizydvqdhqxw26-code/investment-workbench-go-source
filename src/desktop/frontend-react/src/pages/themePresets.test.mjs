import assert from 'node:assert/strict'
import {THEME_PRESETS, auditTokensContrast} from './themePresets.ts'

for (const preset of THEME_PRESETS) {
  for (const mode of ['light', 'dark']) {
    const tokens = mode === 'dark' ? preset.dark : preset.light
    const report = auditTokensContrast(tokens)
    assert.equal(
      report.pass,
      true,
      `${preset.id} (${mode}) WCAG 对比度未达标: ${JSON.stringify(report.failures)}`,
    )
    assert.equal(report.total, 42, '每套主题应覆盖 8×5 + warn/warn-bg + link-fg/link-bg = 42 组对比度')
  }
}

console.log(
  `PASS themePresets: ${THEME_PRESETS.length} 套标准配色 × 浅/深双主题（共 ${THEME_PRESETS.length * 84} 组对比度）全部 ≥ 4.5:1`,
)
