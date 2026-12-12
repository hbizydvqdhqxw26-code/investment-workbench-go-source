import assert from 'node:assert/strict'
import {HSCROLL_MIN_THUMB, hscrollThumb, scrollLeftFromDrag} from './scroll.ts'

// 运行：node --experimental-strip-types src/lib/scroll.test.mjs
// 对应 WB-PANEL-SCROLLBAR-FE 验收：自绘横滑道的几何（宽度/位置/拖动换算），R-WB-126。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// 1. 不需要横条时不给滑道（内容没超出、或还没量到宽度）
eq(hscrollThumb(400, 400, 0), null, '内容正好装下：不出滑道')
eq(hscrollThumb(300, 400, 0), null, '内容比容器窄：不出滑道')
eq(hscrollThumb(401, 400, 0), null, '差 1px 以内当成装得下（浮点/边框噪声）')
eq(hscrollThumb(402, 400, 0)?.max, 2, '超过 1px 才出滑道')
eq(hscrollThumb(800, 0, 0), null, '还没量到宽度：不出滑道')

// 2. 几何：宽度按可视/内容比例，位置按已滚比例
const t = hscrollThumb(800, 400, 0)
eq(t, {w: 200, left: 0, track: 400, max: 400}, '总览：内容 800 可视 400 → 滑块 200、贴左')
eq(hscrollThumb(800, 400, 200), {w: 200, left: 100, track: 400, max: 400}, '滚到一半：滑块在中间')
eq(hscrollThumb(800, 400, 400), {w: 200, left: 200, track: 400, max: 400}, '滚到最右：滑块贴右')
eq(hscrollThumb(800, 400, 999), {w: 200, left: 200, track: 400, max: 400}, 'scrollLeft 超界：夹到最右')
eq(hscrollThumb(800, 400, -50), {w: 200, left: 0, track: 400, max: 400}, 'scrollLeft 为负：夹到最左')

// 3. 最小可抓宽度：内容再长滑块也不小于 24px
eq(HSCROLL_MIN_THUMB, 24, '最小滑块 24px')
eq(hscrollThumb(10000, 300, 0)?.w, 24, '内容很长时滑块收到 24px 为止')
eq(hscrollThumb(10000, 300, 0)?.left, 0, '仍从最左开始')
eq(hscrollThumb(10000, 300, 9700)?.left, 276, '滚到最右时贴住右端（300-24）')

// 4. 拖动换算：与 hscrollThumb 互逆，两端夹住
const mid = hscrollThumb(800, 400, 100) // left 50
eq(scrollLeftFromDrag(100, 100, mid), 300, '滑块右拖 100px → 内容滚 200px（比例 2:1）')
eq(scrollLeftFromDrag(100, -100, mid), 0, '左拖超界夹到 0')
eq(scrollLeftFromDrag(300, 500, mid), 400, '右拖超界夹到 max')
eq(scrollLeftFromDrag(0, 0, mid), 0, '没动就是原位置')
const thin = hscrollThumb(10000, 300, 0) // w 24, track 300, max 9700
eq(scrollLeftFromDrag(0, 138, thin), 4850, '滑块窄时换算比例跟着变（276px 滑道走 9700px）')

// 5. 浮层让位（WB-PANEL-HBAR-NARROW-FE）：滑道只在浮层右缘之外，滑块按剩余长度走
//    默认「盘中」231px 自选：可视 229、内容 694、浮层 138、两端留白 8 → 滑道 83
const nar = hscrollThumb(694, 229, 0, 24, 229 - 138 - 8)
eq(nar.track, 83, '窄容器：滑道长度 = 可视 − 浮层 138 − 留白 8')
eq(nar.max, 465, '可滚距离仍是 scrollWidth − clientWidth')
eq(nar.left, 0, 'scrollLeft 0：滑块贴滑道左端')
eq(nar.w, 27, '滑块宽按「滑道 × 可视 / 内容」缩放（83×229/694≈27），不再按整条可视宽算')
eq(nar.left + nar.w <= nar.track, true, '滑块整根落在滑道里，不会被浮层压住')
const narMax = hscrollThumb(694, 229, 465, 24, 83)
eq(narMax.left, 56, '滚到最右：滑块贴住滑道右端（83−27）')
eq(narMax.left + narMax.w, narMax.track, '最右时滑块右缘与滑道右缘对齐')
eq(hscrollThumb(694, 229, 232, 24, 83)?.left, 28, '滚到一半：滑块落在滑道中间')
eq(hscrollThumb(694, 229, 0, 24, 0), hscrollThumb(694, 229, 0, 24), '传 0 与不传完全一致（宽容器不受影响）')
eq(hscrollThumb(694, 229, 0, 24, 999)?.track, 229, '滑道长度不会超过可视宽')
eq(hscrollThumb(694, 229, 0, 24, 83)?.w >= HSCROLL_MIN_THUMB, true, '收窄后仍不小于最小可抓宽度')
const narDrag = scrollLeftFromDrag(0, 56, nar)
eq(narDrag, 465, '窄容器里把滑块拖到右端 → 内容滚到 max')

console.log(`PASS lib.scroll: ${n} 条断言全部通过`)
