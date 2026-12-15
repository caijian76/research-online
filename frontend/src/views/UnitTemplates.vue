<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h2 class="page-title">本单位模板</h2>
        <p class="page-sub">定义仅本单位成员可使用的容器模板；其他单位不可见，已有环境不受模板后续修改影响</p>
      </div>
    </div>
    <TemplateManager v-if="unit" :key="unit.unit_id" mode="unit" :unit-id="unit.unit_id" />
    <div v-else class="panel">
      <el-empty description="您不是单位的二级管理员" />
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { useAuth } from '@/stores/auth'
import TemplateManager from '@/components/TemplateManager.vue'

const auth = useAuth()
const unit = computed(() => auth.unitAdminUnits[0] || null)
</script>
