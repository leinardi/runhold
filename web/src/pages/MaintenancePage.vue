<script setup lang="ts">
import { RefreshCw, ScanSearch, Scissors } from '@lucide/vue'
import EmptyState from '@/components/EmptyState.vue'
</script>

<template>
  <div class="maintenance">
    <header class="maintenance__header">
      <h1 class="maintenance__title">
        Maintenance
      </h1>
    </header>

    <div class="maintenance__grid">
      <section class="card">
        <h2 class="card__title">
          <RefreshCw
            :size="16"
            :stroke-width="1.75"
            aria-hidden="true"
          />
          Image digest refresh jobs
        </h2>
        <EmptyState
          heading="No jobs configured"
          body="Maintenance scheduling coming in a future release."
        />
        <div class="card__table-header">
          Recent runs
        </div>
        <EmptyState
          heading="No runs yet"
          body="Completed jobs will appear here."
        />
      </section>

      <section class="card">
        <h2 class="card__title">
          <ScanSearch
            :size="16"
            :stroke-width="1.75"
            aria-hidden="true"
          />
          Image scan jobs
        </h2>
        <EmptyState
          heading="No jobs configured"
          body="Maintenance scheduling coming in a future release."
        />
        <div class="card__table-header">
          Recent runs
        </div>
        <EmptyState
          heading="No runs yet"
          body="Completed jobs will appear here."
        />
      </section>

      <section class="card">
        <h2 class="card__title">
          <Scissors
            :size="16"
            :stroke-width="1.75"
            aria-hidden="true"
          />
          Prune jobs
        </h2>
        <EmptyState
          heading="No jobs configured"
          body="Maintenance scheduling coming in a future release."
        />
        <div class="card__table-header">
          Recent runs
        </div>
        <EmptyState
          heading="No runs yet"
          body="Completed jobs will appear here."
        />
      </section>
    </div>
  </div>
</template>

<style scoped>
.maintenance {
  display: flex;
  flex-direction: column;
  gap: var(--space-6);
}

.maintenance__header {
  display: flex;
  align-items: center;
}

.maintenance__title {
  font-size: var(--text-2xl);
  font-weight: 700;
  color: var(--fg);
  margin: 0;
}

.maintenance__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  gap: var(--space-4);
}

.card {
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  padding: var(--space-5);
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}

.card__title {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  font-size: var(--text-base);
  font-weight: 600;
  color: var(--fg);
  margin: 0;
}

.card__table-header {
  font-size: var(--text-xs);
  font-weight: 600;
  color: var(--fg-faint);
  text-transform: uppercase;
  letter-spacing: 0.04em;
  border-top: 1px solid var(--border-subtle);
  padding-top: var(--space-3);
}
</style>
