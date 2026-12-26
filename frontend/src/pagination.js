import { computed, ref, watch } from 'vue'

export function usePagination(source) {
  const page = ref(1)
  const pageSize = ref(10)
  const total = computed(() => source.value.length)
  const maxPage = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)))
  const paged = computed(() => {
    const current = Math.min(page.value, maxPage.value)
    const start = (current - 1) * pageSize.value
    return source.value.slice(start, start + pageSize.value)
  })

  watch(total, () => {
    if (page.value > maxPage.value) page.value = maxPage.value
  })
  watch(pageSize, () => {
    page.value = 1
  })

  function resetPage() {
    page.value = 1
  }

  return { page, pageSize, total, paged, resetPage }
}
