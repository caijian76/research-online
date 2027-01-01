<template>
  <el-tooltip :content="tip || status" placement="top" :disabled="!tip">
    <span class="env-status" :class="`env-status--${tone}`">
      <i class="env-status__dot" aria-hidden="true"></i>{{ info.label }}
    </span>
  </el-tooltip>
</template>

<script setup>
import { computed } from 'vue'
import { statusOf } from '@/utils'

const props = defineProps({
  status: { type: String, default: '' },
  tip: { type: String, default: '' }
})

const info = computed(() => statusOf(props.status))
// 「已停止」共用 neutral 灰样式，与运行中的绿色在色相、明度和圆点形态上同时区分
const tone = computed(() => (props.status === 'stopped' ? 'stopped' : info.value.type))
</script>
