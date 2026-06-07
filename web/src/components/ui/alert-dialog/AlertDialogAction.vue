<script setup lang="ts">
import type { AlertDialogActionProps } from "reka-ui"
import type { HTMLAttributes } from "vue"
import { reactiveOmit } from "@vueuse/core"
import { AlertDialogAction } from "reka-ui"
import type { ButtonVariants } from "@/components/ui/button"
import { Button } from "@/components/ui/button"

const props = defineProps<AlertDialogActionProps & {
  class?: HTMLAttributes["class"]
  variant?: ButtonVariants["variant"]
  size?: ButtonVariants["size"]
}>()

const delegatedProps = reactiveOmit(props, "class", "variant", "size")
</script>

<template>
  <AlertDialogAction v-bind="delegatedProps" as-child>
    <Button :variant="variant ?? 'default'" :size="size ?? 'default'" :class="props.class">
      <slot />
    </Button>
  </AlertDialogAction>
</template>
