import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch, type ComputedRef } from 'vue'

// The inspector docks alongside the project on wide screens. At narrow
// widths it covers controls, so it must contain focus until closed.
export function useInspector(visible: ComputedRef<boolean>, dismiss: () => void) {
  const inspector = ref<HTMLElement | null>(null)
  const heading = ref<HTMLHeadingElement | null>(null)
  const narrow = ref(false)
  const overlay = computed(() => narrow.value && visible.value)
  let query: MediaQueryList | undefined
  let previous: HTMLElement | null = null
  const resize = () => {
    narrow.value = !!query?.matches
  }
  onMounted(() => {
    query = window.matchMedia('(max-width: 1190px)')
    resize()
    query.addEventListener('change', resize)
  })
  onBeforeUnmount(() => query?.removeEventListener('change', resize))
  watch(overlay, async (open, _, cleanup) => {
    let current = true
    cleanup(() => {
      current = false
    })
    if (open) {
      const element = document.activeElement
      previous =
        element instanceof HTMLElement && element !== document.body && !inspector.value?.contains(element)
          ? element
          : null
      await nextTick()
      if (current)
        inspector.value?.querySelector<HTMLElement>('[data-close-inspector]')?.focus({ preventScroll: true })
    } else {
      await nextTick()
      if (!current || visible.value || document.querySelector('dialog[open]')) return
      const focus = previous?.isConnected && !previous.closest('[inert]') ? previous : heading.value
      focus?.focus({ preventScroll: true })
      previous = null
    }
  })
  function inspectorKeys(event: KeyboardEvent) {
    if (event.defaultPrevented || !overlay.value || !inspector.value) return
    if (event.key === 'Escape') {
      event.preventDefault()
      dismiss()
      return
    }
    if (event.key !== 'Tab') return
    const items = Array.from(
      inspector.value.querySelectorAll<HTMLElement>(
        'button, a[href], input, select, textarea, summary, [tabindex]',
      ),
    ).filter(
      (el) =>
        el.tabIndex >= 0 && !el.matches(':disabled') && !el.closest('[inert]') && el.getClientRects().length,
    )
    const first = items[0],
      last = items[items.length - 1]
    if (!first || !last) return
    if (
      (event.shiftKey && document.activeElement === first) ||
      (!event.shiftKey && document.activeElement === last)
    ) {
      event.preventDefault()
      const destination = event.shiftKey ? last : first
      destination.focus()
    }
  }
  function showHeading() {
    void nextTick(() => {
      if (overlay.value) return
      window.scrollTo({ top: 0, behavior: 'instant' })
      heading.value?.focus({ preventScroll: true })
    })
  }
  return { inspector, heading, overlay, inspectorKeys, showHeading }
}
