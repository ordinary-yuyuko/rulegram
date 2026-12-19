import { useI18n } from 'vue-i18n'

export function useIssueText() {
  const { t, te } = useI18n()
  return {
    error: (code: string) => (te(`graphError.${code}`) ? t(`graphError.${code}`) : t('graphError.unknown')),
    warning: (code: string) => (te(`graphWarning.${code}`) ? t(`graphWarning.${code}`) : t('graphWarning.unknown')),
  }
}
