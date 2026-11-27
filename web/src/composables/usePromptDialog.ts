import { h, ref } from 'vue'
import { NInput, useDialog } from 'naive-ui'

export interface PromptOptions {
  title: string
  label?: string
  defaultValue?: string
  placeholder?: string
  confirmText?: string
  cancelText?: string
  requiredMessage?: string
}

export function usePromptDialog() {
  const dialog = useDialog()

  function prompt(opts: PromptOptions): Promise<string | null> {
    return new Promise((resolve) => {
      const inputVal = ref(opts.defaultValue ?? '')
      let resolved = false
      const finish = (val: string | null) => {
        if (resolved) return
        resolved = true
        resolve(val)
      }

      const d = dialog.create({
        title: opts.title,
        showIcon: false,
        style: { width: '440px', maxWidth: '92vw' },
        positiveText: opts.confirmText || '确认',
        negativeText: opts.cancelText || '取消',
        content: () =>
          h('div', { style: 'display: flex; flex-direction: column; gap: 8px; padding-top: 4px;' }, [
            opts.label
              ? h('div', { style: 'font-size: 13px; color: #475569; line-height: 1.5;' }, opts.label)
              : null,
            h(NInput, {
              value: inputVal.value,
              'onUpdate:value': (v: string) => {
                inputVal.value = v
              },
              placeholder: opts.placeholder || '请输入...',
              autofocus: true,
              clearable: true,
              onKeydown: (e: KeyboardEvent) => {
                if (e.key === 'Enter' && inputVal.value.trim()) {
                  e.preventDefault()
                  finish(inputVal.value.trim())
                  d.destroy()
                }
              }
            })
          ]),
        onPositiveClick: () => {
          const trimmed = inputVal.value.trim()
          if (!trimmed) {
            return false
          }
          finish(trimmed)
          return true
        },
        onNegativeClick: () => {
          finish(null)
        },
        onClose: () => {
          finish(null)
        },
        onMaskClick: () => {
          finish(null)
        }
      })
    })
  }

  return { prompt }
}
