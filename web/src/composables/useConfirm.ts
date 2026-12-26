import { useDialog, type DialogOptions } from 'naive-ui'
import { useI18n } from 'vue-i18n'

export interface ConfirmOptions {
  tone: 'danger' | 'warning'
  title: DialogOptions['title']
  content: DialogOptions['content']
  positiveText: string
  negativeText?: string
  action: () => Promise<unknown>
}

export function useConfirm() {
  const dialog = useDialog()
  const { t } = useI18n()

  function confirm(o: ConfirmOptions): Promise<boolean> {
    return new Promise<boolean>((resolve, reject) => {
      let busy = false
      let done = false
      const finish = (settle: () => void) => {
        if (done) return
        done = true
        settle()
      }
      const dismiss = () => {
        if (busy) return false
        finish(() => { resolve(false); })
      }
      const open = o.tone === 'danger' ? dialog.error : dialog.warning
      const d = open({
        title: o.title,
        content: o.content,
        positiveText: o.positiveText,
        negativeText: o.negativeText ?? t('common.cancel'),
        onPositiveClick: async () => {
          if (busy) return false
          busy = true
          d.loading = true
          d.negativeButtonProps = { disabled: true }
          d.closable = false
          d.maskClosable = false
          d.closeOnEsc = false
          try {
            await o.action()
            finish(() => { resolve(true); })
          } catch (e) {
            // eslint-disable-next-line @typescript-eslint/prefer-promise-reject-errors -- rethrows the action's own error unchanged
            finish(() => { reject(e); })
          }
          return true
        },
        onNegativeClick: dismiss,
        onClose: dismiss,
        onMaskClick: () => void dismiss(),
        onEsc: () => void dismiss(),
        onAfterLeave: () => { finish(() => { resolve(false); }); },
      })
    })
  }

  return { confirm }
}
