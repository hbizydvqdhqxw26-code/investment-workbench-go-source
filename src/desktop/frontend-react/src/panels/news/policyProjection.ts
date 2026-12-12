import {backend} from '../../core/backend'
import {peekFeed, useFeed} from '../../core/feed'
import {policyKey, policyPacket, type PolicyQuery, type PolicyPacket} from '../../core/policyArchive'
import type {Snapshot} from '../../core/panels'
async function loadPolicy(query: PolicyQuery) {
  const read = backend().ReadPolicyNewsArchive
  if (!read) throw new Error('当前程序尚未接入政策归档，请更新桌面程序')
  const packet = policyPacket(await read(query))
  if (packet.status === 'unavailable') throw new Error(Object.values(packet.errors).join('；') || packet.note || '政策归档不可用')
  return {data:packet,asOf:packet.as_of,fetchedAt:packet.fetched_at}
}
export function usePolicy(query: PolicyQuery) { return useFeed(policyKey(query),()=>loadPolicy(query),()=>300_000) }
export function policySnapshot(query: PolicyQuery): Snapshot {
  const feed = peekFeed<PolicyPacket>(policyKey(query)), p=feed.data
  return {type:'news',source:'frozen',provider:p?.provider,projection:'policy_news_archive',params:{...query},
    asOf:p?.as_of??null,fetchedAt:p?.fetched_at??null,status:feed.error?(p?'stale':'unavailable'):p?.status??'unavailable',
    errors:feed.error?{archive:feed.error}:p?.errors??{},note:p?.note??'政策归档尚未读取',units:p?.units??{},data:p?.data??null}
}
