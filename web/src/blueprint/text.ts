import { useI18n } from 'vue-i18n'
import type { Issue } from './issues'

export type IssueLike = string | Pick<Issue, 'code' | 'param' | 'detail'>

export function useIssueText() {
  const { t, te } = useI18n()
  const render = (base: 'graphError' | 'graphWarning', item: IssueLike) => {
    const i = typeof item === 'string' ? { code: item } : item
    if (!te(`${base}.${i.code}`)) return t(`${base}.unknown`)
    return t(`${base}.${i.code}`, { param: i.param ?? '', detail: i.detail ?? '' })
  }
  return {
    error: (item: IssueLike) => render('graphError', item),
    warning: (item: IssueLike) => render('graphWarning', item),
  }
}
