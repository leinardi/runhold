<script setup lang="ts">
import type { AlertDialogCancelProps } from "reka-ui"
import type { HTMLAttributes } from "vue"
import { reactiveOmit } from "@vueuse/core"
import { AlertDialogCancel } from "reka-ui"
import type { ButtonVariants } from "@/components/ui/button"
import { Button } from "@/components/ui/button"

const props = defineProps<AlertDialogCancelProps & {
  class?: HTMLAttributes["class"]
  variant?: ButtonVariants["variant"]
  size?: ButtonVariants["size"]
}>()

const delegatedProps = reactiveOmit(props, "class", "variant", "size")
</script>

<template>
  <AlertDialogCancel v-bind="delegatedProps" as-child>
    <Button :variant="variant ?? 'outline'" :size="size ?? 'default'" :class="props.class">
      <slot />
    </Button>
  </AlertDialogCancel>
</template>
