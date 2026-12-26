import { onBeforeUnmount, onMounted, toValue, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import { useDialog } from 'naive-ui'

export interface UnsavedText {
  title?: string
  body?: string
}

export function useUnsavedGuard(dirty: Ref<boolean> | (() => boolean), text: () => UnsavedText = () => ({})) {
  const { t } = useI18n()
  const dialog = useDialog()

  function confirmLeave(): Promise<boolean> {
    const words = text()
    return new Promise((resolve) => {
      let settled = false
      const settle = (ok: boolean) => {
        if (settled) return
        settled = true
        resolve(ok)
      }
      dialog.warning({
        title: words.title ?? t('unsaved.title'),
        content: words.body ?? t('unsaved.body'),
        positiveText: t('unsaved.leave'),
        negativeText: t('unsaved.stay'),
        onPositiveClick: () => { settle(true); },
        onNegativeClick: () => { settle(false); },
        onClose: () => { settle(false); },
        onMaskClick: () => { settle(false); },
        onEsc: () => { settle(false); },
        onAfterLeave: () => { settle(false); },
      })
    })
  }

  const guard = () => (toValue(dirty) ? confirmLeave() : true)
  onBeforeRouteLeave(guard)
  onBeforeRouteUpdate(guard)

  function onBeforeUnload(e: BeforeUnloadEvent) {
    if (!toValue(dirty)) return
    e.preventDefault()
    // 旧版 Chrome 和 Safari 只认 returnValue
    // eslint-disable-next-line @typescript-eslint/no-deprecated -- older Chrome and Safari need returnValue
    e.returnValue = ''
  }
  onMounted(() => { window.addEventListener('beforeunload', onBeforeUnload); })
  onBeforeUnmount(() => { window.removeEventListener('beforeunload', onBeforeUnload); })

  return { confirmLeave }
}
