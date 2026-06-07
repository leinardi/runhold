<script setup lang="ts">
import { Compass } from '@lucide/vue'
import EmptyState from '@/components/EmptyState.vue'
</script>

<template>
  <div class="not-found-page">
    <EmptyState
      heading="Page Not Found"
      body="The page you are looking for does not exist or has been moved."
      cta-label="Return to Dashboard"
      cta-to="/"
    >
      <template #icon>
        <Compass
          :size="24"
          :stroke-width="1.75"
        />
      </template>
    </EmptyState>
  </div>
</template>

<style scoped>
.not-found-page {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: calc(100vh - 120px);
}
</style>
