import { onBeforeUnmount, onMounted, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import { useDialog } from 'naive-ui'

export function useUnsavedGuard(dirty: Ref<boolean>) {
  const { t } = useI18n()
  const dialog = useDialog()

  function confirmLeave(): Promise<boolean> {
    return new Promise((resolve) => {
      let settled = false
      const settle = (ok: boolean) => {
        if (settled) return
        settled = true
        resolve(ok)
      }
      dialog.warning({
        title: t('unsaved.title'),
        content: t('unsaved.body'),
        positiveText: t('unsaved.leave'),
        negativeText: t('unsaved.stay'),
        autoFocus: false,
        onPositiveClick: () => settle(true),
        onNegativeClick: () => settle(false),
        onClose: () => settle(false),
        onMaskClick: () => settle(false),
        onEsc: () => settle(false),
        onAfterLeave: () => settle(false),
      })
    })
  }

  const guard = () => (dirty.value ? confirmLeave() : true)
  onBeforeRouteLeave(guard)
  onBeforeRouteUpdate(guard)

  function onBeforeUnload(e: BeforeUnloadEvent) {
    if (!dirty.value) return
    e.preventDefault()
    // 旧版 Chrome 和 Safari 只认 returnValue
    e.returnValue = ''
  }
  onMounted(() => window.addEventListener('beforeunload', onBeforeUnload))
  onBeforeUnmount(() => window.removeEventListener('beforeunload', onBeforeUnload))

  return { confirmLeave }
}
