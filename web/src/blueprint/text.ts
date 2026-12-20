import { useI18n } from 'vue-i18n'
import type { Issue } from './issues'

export type IssueLike = string | Pick<Issue, 'code' | 'param' | 'detail'>

export function useIssueText() {
  const { t, te } = useI18n()
  const typeName = (type: string) => (te(`blueprintTerms.type.${type}`) ? t(`blueprintTerms.type.${type}`) : type)
  const render = (base: 'graphError' | 'graphWarning', item: IssueLike) => {
    const i = typeof item === 'string' ? { code: item } : item
    if (!te(`${base}.${i.code}`)) return t(`${base}.unknown`)
    const [want = '', have = ''] = (i.param ?? '').split(',')
    return t(`${base}.${i.code}`, { param: i.param ?? '', detail: i.detail ?? '', want: typeName(want), have: typeName(have) })
  }
  return {
    error: (item: IssueLike) => render('graphError', item),
    warning: (item: IssueLike) => render('graphWarning', item),
  }
}
