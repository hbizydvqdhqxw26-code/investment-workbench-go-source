import {useEffect, useState} from 'react'
import {usePolicy} from './policyProjection'
import {policyKey, policyQuery, policyQuestion, policyLink} from '../../core/policyArchive'
import {refreshFeed} from '../../core/feed'
import {execute} from '../../core/commands'
import {app} from '../../core/appState'
import {sendToComposer} from '../../core/composerDraft'
import {showToast} from '../../core/toast'
import type {PanelInstance} from '../../core/appState'
import {PanelFoot} from '../../canvas/PanelStates'

export function PolicyArchive({panel}: {panel: PanelInstance}) {
  const query = policyQuery(panel.params), feed=usePolicy(query), packet=feed.data, data=packet?.data
  const [form,setForm]=useState(query)
  useEffect(()=>{setForm(query)},[query.start_date,query.end_date,query.source,query.keyword])
  const apply=(patch:Record<string,unknown>)=>void execute('panel.setParams',{panelId:panel.id,params:{...panel.params,...patch}})
  const submit=()=>{
    if (!form.start_date || !form.end_date || form.start_date > form.end_date) {showToast('请选择有效的起止日期',{tone:'error'});return}
    apply({policyStart:form.start_date,policyEnd:form.end_date,policySource:form.source.trim(),policyKeyword:form.keyword.trim(),policyCursor:null})
    if (JSON.stringify({...form,cursor:undefined})===JSON.stringify({...query,cursor:undefined}))refreshFeed(policyKey(query))
  }
  return <div className="flex min-h-0 flex-1 flex-col" data-policy-archive>
    <form className="flex flex-wrap items-center gap-1.5 px-2 py-2 text-[11px]" onSubmit={e=>{e.preventDefault();submit()}}>
      <input type="date" aria-label="政策开始日期" className="field min-w-0" value={form.start_date} onChange={e=>setForm({...form,start_date:e.target.value})}/>
      <span>至</span><input type="date" aria-label="政策结束日期" className="field min-w-0" value={form.end_date} onChange={e=>setForm({...form,end_date:e.target.value})}/>
      <input aria-label="政策来源" className="field w-44" placeholder="来源全名，留空查全部" value={form.source} onChange={e=>setForm({...form,source:e.target.value})}/>
      <input aria-label="政策标题关键词" className="field w-40" placeholder="标题关键词" value={form.keyword} onChange={e=>setForm({...form,keyword:e.target.value})}/>
      <button className="btn" type="submit">查询</button>
    </form>
    <div className="flex min-h-0 flex-1 flex-col overflow-auto px-2.5 text-[12px]">
      <p className="pb-2 text-[11px] text-muted">已归档标题与原文链接 · 发布日期不等于首次入库时间</p>
      {feed.error&&<p role="alert" className="pb-2 text-warn">{feed.error}{packet?'；保留上次结果':''}<button className="btn ml-2" onClick={()=>refreshFeed(policyKey(query))}>重试</button></p>}
      {!packet && !feed.error && <p>正在读取政策归档…</p>}
      {data?.current_state.total_matches===0&&<p>所选条件没有归档记录。</p>}
      {data?.process.map(row=><article key={row.id} className="border-t border-inner py-2.5">
        <div className="mb-1 flex flex-wrap gap-x-3 text-[10.5px] text-muted"><time>{row.date}</time><span>{row.source}</span></div>
        <div className="flex items-start justify-between gap-2">
          <strong className="font-medium leading-relaxed">{row.title}</strong>
          <button type="button" className="btn shrink-0" onClick={()=>{app.set(s=>({...s,aiOpen:true,aiTab:'chat'}));sendToComposer(policyQuestion(row));showToast('问题已放入对话输入框')}}>问 AI</button>
        </div>
        <div className="mt-1 flex flex-wrap items-center gap-x-3 text-[10.5px] text-faint">
          <span>首次入库 {row.fetched_at||'未知'} · 上海时间</span>
          {policyLink(row.url)&&<a className="text-accent" href={policyLink(row.url)!} target="_blank" rel="noreferrer" onClick={e=>{if(window.runtime?.BrowserOpenURL){e.preventDefault();window.runtime.BrowserOpenURL(policyLink(row.url)!)}}}>查看原文 ↗</a>}
        </div>
      </article>)}
      {data?.gaps?.length ? <details className="py-2 text-[11px] text-muted"><summary>归档范围与缺口</summary>{data.gaps.map((g,i)=><p key={i}>{g}</p>)}</details>:null}
    </div>
    <div className="flex items-center justify-between gap-2 border-t border-inner px-2 py-1 text-[11px]">
      <span>本页 {data?.process.length??'—'} / 匹配 {data?.current_state.total_matches??'—'} 条</span>
      <div className="flex gap-1"><button className="btn" disabled={!query.cursor} onClick={()=>apply({policyCursor:null})}>回到首页</button><button className="btn" disabled={!data?.current_state.has_more||feed.refreshing} onClick={()=>apply({policyCursor:data?.current_state.next_cursor})}>下一页</button></div>
    </div>
    <PanelFoot left="政策归档 · 正文未入库" right={packet?.as_of?'最新发布 '+packet.as_of:undefined}/>
  </div>
}
