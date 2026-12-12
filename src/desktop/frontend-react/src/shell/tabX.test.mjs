import assert from 'node:assert/strict'
import {IDLE_ARM, X_APPROACH_PX, X_BAND_PX, inApproachBand, inXBand, nextArm, rearmOnSwitch, xClickAction, xHittable} from './tabX.ts'

// 运行：node --experimental-strip-types src/shell/tabX.test.mjs
// 对应 WB-TABS-X-DBLCLICK-FE 的判据 1/2/3：双击页签（含右缘 X 带、含「第一击才让它选中」）
// 必须进重命名而不是删除确认；单点可见的 X 仍进删除确认；不用 setTimeout 猜双击。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

/** 按事件序列推进，返回每一步之后的状态（方便看「这一击打在哪」）。 */
function run(events) {
  let s = IDLE_ARM
  return events.map(([kind, inBand]) => {
    s = nextArm(s, kind, inBand)
    return {...s, hit: xHittable(s) ? 'x' : 'tab'}
  })
}

// 1. 命中带几何：页签右缘（right）往左 21px；右缘外面不算
eq(X_BAND_PX, 21, 'X 带宽 = X 宽 18 + 右距 3')
eq(inXBand(100, 100), true, '贴着右缘：在带内')
eq(inXBand(79, 100), true, '右缘往左正好 21px：在带内（左闭）')
eq(inXBand(78.9, 100), false, '再往左一点：带外')
eq(inXBand(101, 100), false, '越过右缘：带外')
eq(inXBand(200, 173), false, '页签外')
eq(inXBand(95, 100, 10), true, '带宽可传：右缘往左 10px 内')
eq(inXBand(89, 100, 10), false, '带宽可传：超出即带外')

// 2. 判据 1 的主场景：未选中页签、右缘内侧 10px、两击落在同一处（页签右缘 173 → x=163）
{
  // 指针先挪到这个页签上（此刻页签还没选中、X 也没渲染，但状态照走），再连按两下
  const steps = run([['move', true], ['down', true], ['move', true], ['down', true]])
  eq(steps.map(s => s.armed), [true, false, false, false], '第一击按下就收起；带内手抖不放行；第二击仍不可点')
  eq(steps[1].hit, 'tab', '第一击按下之后 X 已不可点：刚渲染出来的 X 不会截走这一击的 click')
  eq(steps.map(s => s.hit).slice(1), ['tab', 'tab', 'tab'], '此后每一击都落到页签上 → 浏览器派 dblclick → 重命名')
}

// 3. 判据 2：单点可见的 X —— 指针是**从外面**移进带里的
//    （落在 X 上的按下不喂 'down'：组件里直通，否则 pointerdown 就把 X 改成不可点、click 会丢）
{
  const steps = run([['move', false], ['move', true]])
  eq(steps[1].armed, true, '从带外移进带内：允许点 X')
  eq(steps[1].hit, 'x', '这一击打在 X 上 → 弹删除确认')
}
// 指针本来就在带内、直接按：也是单点 X
eq(xHittable(nextArm(IDLE_ARM, 'move', true)), true, '移进来后直接按 → X')

// 4. 判据 1 的「第一击才把它变成选中态」：X 是按下后才渲染出来的
{
  const s1 = nextArm(IDLE_ARM, 'move', true)   // 指针已在带内（页签未选中，X 不存在）
  eq(s1.armed, true, '移进带内（此时页签未选中）先记成可点')
  const s2 = nextArm(s1, 'down', true)          // 第一击：切换选中，X 这时才出现
  eq({armed: s2.armed, inBand: s2.inBand}, {armed: false, inBand: true}, '第一击按下 → 刚出现的 X 不可点')
  const s3 = nextArm(s2, 'move', true)          // 双击之间原地小抖动
  eq(s3.armed, false, '带内抖动不算「重新进入」')
  eq(xHittable(s3), false, '第二击穿透到页签 → 重命名')
}

// 5. 真的移出去再回来：那是新的一次点击意图，允许点 X
{
  const steps = run([['move', true], ['down', true], ['move', false], ['move', true]])
  eq(steps.map(s => s.armed), [true, false, false, true], '出带收起，再进来重新允许')
  eq(steps[3].hit, 'x', '重新进入后的这一击打 X')
}

// 6. 移出页签（pointerleave）一律回到初始态
{
  const s = nextArm({armed: true, inBand: true}, 'leave', true)
  eq(s, IDLE_ARM, '离开页签 → 初始态（armed=false, inBand=false）')
  eq(nextArm({armed: true, inBand: true}, 'leave', false), IDLE_ARM, 'leave 不看 inBand')
}

// 7. 在带外按下：不算「已在带内」，之后移到带上仍可点（双击两击不在同一处，本来就不是一次双击）
{
  const a = nextArm(IDLE_ARM, 'down', false)
  eq({armed: a.armed, inBand: a.inBand}, {armed: false, inBand: false}, '带外按下：不可点、inBand=false')
  const b = nextArm(a, 'move', true)
  eq(b.armed, true, '从带外移进带内 → 允许点 X')
}

// 8. 不依赖时间：同一个状态给几次就是几次，没有计时器参与（纯函数，输入相同输出相同）
{
  const s = {armed: false, inBand: true}
  eq(nextArm(s, 'move', true), nextArm(s, 'move', true), '同输入同输出，无隐式计时')
  eq(nextArm(s, 'move', true).armed, false, '已经在带内：移动不放行（这就是「第二击」能穿透的原因）')
}

// 9. 状态推进不改原对象（React 里 ref 持有它）
{
  const base = {...IDLE_ARM}
  nextArm(base, 'move', true)
  eq(base, IDLE_ARM, 'nextArm 不就地改入参')
}

// 10. 换页签（active 变化）不能忘掉「指针本来就在带内」——第 2 轮复现：
//     未选中页签右缘按下（选中它）→ 两击之间 1~2px 手抖 → 第二击弹删除确认。
//     旧实现把状态重置成 IDLE_ARM（inBand=false），手抖被当成「移进来」重新武装。
{
  const afterPress = nextArm(IDLE_ARM, 'down', true)          // 第一击：按下即在带内
  eq(afterPress, {armed: false, inBand: true}, '第一击按下：收起，并记住指针在带内')
  const afterSwitch = rearmOnSwitch(afterPress, 163, 173)     // active 变化：指针仍在带内
  eq(afterSwitch, {armed: false, inBand: true}, '换页签后仍不可点，但记得指针在带内')
  const jitter = nextArm(afterSwitch, 'move', true)           // 1~2px 手抖，还在带内
  eq(jitter.armed, false, '带内手抖不重新武装')
  eq(xHittable(jitter), false, '第二击穿透到页签 → 重命名（不是删除确认）')
  const second = nextArm(jitter, 'down', true)
  eq({armed: second.armed, hit: xHittable(second)}, {armed: false, hit: false}, '第二击仍落在页签上')
  // 换页签前指针在带外（点在页签中部选中它）：换页签后第一次移进带仍应放行
  const outSwitch = rearmOnSwitch(IDLE_ARM, 140, 173)
  eq(outSwitch, {armed: false, inBand: false}, '带外换页签：inBand=false')
  eq(nextArm(outSwitch, 'move', true).armed, true, '之后移进带内 → 允许点 X（单点删除不受影响）')
  // 几何位移、带子挪到指针底下：按新右缘再算一次，算在带内（保守：不许直接放行）
  eq(rearmOnSwitch(IDLE_ARM, 175, 190), {armed: false, inBand: true}, '指针落在新带内 → 记住在带内')
}

// 11. 第 2 轮窄边界：**首个页签**选中后右缘外扩，带子整体右移。
//     实测几何：未选中 72…115（带 94…115），第一击在 105（右缘内 10px）；
//     选中后页签 72…128、X 盒 107…125（带 107…128）。两击之间手抖 2~3px **向右进入 X 盒并停住**，
//     第二击落在 107/108。按新几何重算会把 105 判成带外 → 107 被当成「移进来」→ 第二击打中 X。
//     正解：按下时已记下 inBand=true，换页签必须保留它，抖动到新带里也不算「进入」。
{
  const press = nextArm(IDLE_ARM, 'down', true)               // 105 在旧带 94…115 内
  eq(press, {armed: false, inBand: true}, '第一击 105：在旧带内 → 收起并记住')
  const switched = rearmOnSwitch(press, 105, 128)             // 新带 107…128：按新几何 105 在带外
  eq(switched, {armed: false, inBand: true}, '换页签保留按下时的 inBand（不因几何右移而丢）')
  for (const dx of [107, 108]) {
    const moved = nextArm(switched, 'move', inXBand(dx, 128)) // 抖进新 X 盒并停住
    eq(inXBand(dx, 128), true, `x=${dx} 落在新带 107…128 内`)
    eq(xHittable(moved), false, `x=${dx} 抖动不武装，第二击仍落页签`)
    const click2 = nextArm(moved, 'down', true)
    eq(xHittable(click2), false, `x=${dx} 第二击不可点 → 重命名`)
  }
  // 抖出去再抖回来，同样不武装
  const out = nextArm(switched, 'move', inXBand(104, 128))
  eq({armed: out.armed, inBand: out.inBand}, {armed: false, inBand: false}, '真的移出带外（104）才清 inBand')
  eq(xHittable(nextArm(out, 'move', inXBand(107, 128))), true, '移出再移进 = 另一次点击意图 → 允许点 X')
}

// 12. 第 4 轮：真实鼠标从 105 到 107 必然经过 106（pointermove 按像素发），
//     106 落在新带左侧——按命中带算就是「离开带外」，紧接着 107 成了「从外移进来」。
//     移动判定改用「接近带」（命中带 + 8px），中间那一个像素不算离开。
{
  eq(X_APPROACH_PX, 8, '接近余量 8px')
  eq(inApproachBand(106, 128), true, '106 在接近带内（命中带 107…128 之外但 8px 以内）')
  eq(inXBand(106, 128), false, '106 仍不在命中带（X 本身不扩）')
  eq(inApproachBand(98, 128), false, '98 在接近带外（左缘 99）')
  eq(inApproachBand(99, 128), true, '99 贴着接近带左缘（左闭）')
  const press = nextArm(IDLE_ARM, 'down', inXBand(105, 115))        // 105 在旧命中带 94…115
  eq(press, {armed: false, inBand: true}, '按下：收起并记住在带内')
  const switched = rearmOnSwitch(press, 105, 128)                   // 新带 107…128
  const mid = nextArm(switched, 'move', inApproachBand(106, 128))   // 经过 106
  eq(xHittable(mid), false, '经过 106 不让 xHittable 变 true')
  const at107 = nextArm(mid, 'move', inApproachBand(107, 128))      // 停在 107
  eq(xHittable(at107), false, '到 107 仍不可点 → 第二击穿透到页签')
  const away = nextArm(at107, 'move', inApproachBand(98, 128))      // 真的移远
  eq({armed: away.armed, inBand: away.inBand}, {armed: false, inBand: false}, '移出接近带才清 inBand')
  eq(nextArm(away, 'move', inApproachBand(107, 128)).armed, true, '离开后再进来 = 另一次点击意图 → 放行')
}

// 13. 双击语义兜底：X 上的一次 click 若是双击的第二击（detail>1），一律不删。
//     带子几何怎么变、中间走了几个像素都不影响——这是浏览器自己的双击判定。
{
  const armed = {armed: true, inBand: true}
  eq(xClickAction(2, armed), 'pass', '双击第二击（detail=2）不弹删除')
  eq(xClickAction(3, armed), 'pass', '连击后续（detail=3）也不删')
  eq(xClickAction(1, armed), 'delete', '单击（detail=1）且可点 → 删除')
  eq(xClickAction(1, IDLE_ARM), 'pass', '不可点时的单击不删（事件本来也到不了 X）')
  // 105 → 106 → 107 → 第二击：即便跑到 107 把 X 变成可点，detail=2 也不删
  const path = nextArm(nextArm(nextArm(IDLE_ARM, 'down', true), 'move', true), 'move', true)
  eq(xClickAction(2, path), 'pass', '带内移动后落到 X 的第二击仍不删')
}

console.log(`tabX.test.mjs: ${n} assertions passed`)
