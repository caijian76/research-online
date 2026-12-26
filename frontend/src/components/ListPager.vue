<template>
  <div v-if="total > 0" class="list-pager">
    <el-pagination
      background
      layout="total, sizes, prev, pager, next, jumper"
      :total="total"
      :current-page="page"
      :page-size="size"
      :page-sizes="[10, 20, 50, 100]"
      @size-change="onSizeChange"
      @current-change="onCurrentChange"
    />
  </div>
</template>

<script setup>
defineProps({
  total: { type: Number, default: 0 },
  page: { type: Number, default: 1 },
  size: { type: Number, default: 10 }
})
const emit = defineEmits(['update:page', 'update:size'])

function onSizeChange(value) {
  emit('update:size', value)
  emit('update:page', 1)
}

function onCurrentChange(value) {
  emit('update:page', value)
}
</script>

<style scoped>
.list-pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
}
</style>
