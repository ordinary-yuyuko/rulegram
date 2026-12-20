import { useI18n } from 'vue-i18n'
import type { Issue } from './issues'

export type IssueLike = string | Pick<Issue, 'code' | 'param' | 'detail'>

const LISTED = new Set(['expr_value_not_allowed'])

export function useIssueText() {
  const { t, te } = useI18n()
  const typeName = (type: string) => (te(`blueprintTerms.type.${type}`) ? t(`blueprintTerms.type.${type}`) : type)
  const render = (base: 'graphError' | 'graphWarning', item: IssueLike) => {
    const i = typeof item === 'string' ? { code: item } : item
    if (!te(`${base}.${i.code}`)) return t(`${base}.unknown`)
    const listed = base === 'graphError' && LISTED.has(i.code)
    const allowed = listed ? (i.detail ?? '').split(',').filter((v) => v !== '') : []
    if (listed && !allowed.length && te(`graphErrorBare.${i.code}`)) return t(`graphErrorBare.${i.code}`, { param: i.param ?? '' })
    const [want = '', have = ''] = (i.param ?? '').split(',')
    return t(`${base}.${i.code}`, {
      param: i.param ?? '',
      detail: i.detail ?? '',
      want: typeName(want),
      have: typeName(have),
      allowed: allowed.join(t('blueprintTerms.listSep')),
      item: te(`blueprintTerms.grant.${i.param}`) ? t(`blueprintTerms.grant.${i.param}`) : (i.param ?? ''),
    })
  }
  return {
    error: (item: IssueLike) => render('graphError', item),
    warning: (item: IssueLike) => render('graphWarning', item),
  }
}
