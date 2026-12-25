export type LookupBudgetField = 'lookups' | 'window_seconds'

export const LOOKUP_BUDGET_RANGE: Record<LookupBudgetField, { min: number; max: number }> = {
  lookups: { min: 1, max: 50 },
  window_seconds: { min: 1, max: 60 },
}
