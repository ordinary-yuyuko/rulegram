import { beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { i18n } from '../../i18n'
import type { Issue } from '../issues'
import FieldIssues from './FieldIssues.vue'

function show(codes: (string | Issue)[], source?: string) {
  return mount(FieldIssues, { props: { codes, source }, global: { plugins: [i18n] } })
}

describe('FieldIssues', () => {
  beforeEach(() => {
    i18n.global.locale.value = 'en'
  })

  it('puts the parameter of an expression error in its text and shows the offending slice', () => {
    const w = show([{ path: 'config/expr', code: 'expr_unknown_field', from: 3, to: 7, param: 'mony' }], 'd1.mony.prob >= 0.5')
    expect(w.text()).toContain('There is no field mony')
    expect(w.get('[data-testid="issue-slice"]').text()).toBe('mony')
  })

  it('shows the original text of expr_other', () => {
    const w = show([{ path: 'config/expr', code: 'expr_other', from: 3, to: 5, detail: 'cannot fetch ad from <nil>' }], 'd2.ad.answer == "yes"')
    expect(w.text()).toContain('The condition expression failed: cannot fetch ad from <nil>')
    expect(w.get('[data-testid="issue-slice"]').text()).toBe('ad')
  })

  it('names both blueprint types of a type mismatch', () => {
    expect(show([{ path: '', code: 'edge_type_mismatch', param: 'message,decision' }]).text()).toBe('Needs Message, this is Decision result')
    i18n.global.locale.value = 'zh-CN'
    expect(show([{ path: '', code: 'edge_type_mismatch', param: 'message,decision' }]).text()).toBe('需要消息，这里是决策结果')
    expect(show([{ path: 'config/expr', code: 'expr_value_not_allowed', from: 16, to: 21, param: 'yse' }], 'd1.ad.answer == "yse"').text()).toContain('「yse」不是这个字段可能的值')
  })

  it('lists the values a field can take when a string is not one of them', () => {
    const issue = { path: 'config/expr', code: 'expr_value_not_allowed', from: 16, to: 21, param: 'yse', detail: 'yes,no' }
    expect(show([issue]).text()).toBe('"yse" is not a value this field can have; it can only be yes, no')
    expect(show([{ ...issue, param: 'scm', detail: 'ad,scam,other' }]).text()).toBe('"scm" is not a value this field can have; it can only be ad, scam, other')
    expect(show([{ ...issue, detail: undefined }]).text()).toBe('"yse" is not a value this field can have')
    i18n.global.locale.value = 'zh-CN'
    expect(show([issue]).text()).toBe('「yse」不是这个字段可能的值，只能是 yes、no')
    expect(show([{ ...issue, detail: '' }]).text()).toBe('「yse」不是这个字段可能的值')
  })

  it('takes plain codes, falls back for unknown ones and shows no slice without a range or source', () => {
    expect(show(['required', 'no_such_code']).text()).toBe('Required · Not valid')
    expect(show([{ path: 'config/expr', code: 'expr_syntax', from: 0, to: 2 }]).find('[data-testid="issue-slice"]').exists()).toBe(false)
    expect(show([{ path: 'ref', code: 'ref_reserved' }], 'x').find('[data-testid="issue-slice"]').exists()).toBe(false)
    expect(show([]).find('p').exists()).toBe(false)
  })
})
