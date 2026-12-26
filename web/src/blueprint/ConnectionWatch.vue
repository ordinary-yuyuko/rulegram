<script setup lang="ts">
import { watch } from 'vue'
import { useConnection, type ConnectionState } from '@xyflow/vue'

const emit = defineEmits<{ change: [state: ConnectionState] }>()
const connection = useConnection()
watch(connection, (s) => { emit('change', s); })
</script>

<template>
  <span hidden />
</template>
